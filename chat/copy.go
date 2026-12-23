//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// Copied is a conversation as it was at one moment, to share, print or
// export: what is on screen, without the thinking or what the tools read.
type Copied struct {
	Title    string         `json:"title"`
	Turns    []CopiedTurn   `json:"turns"`
	Canvases []CopiedCanvas `json:"canvases,omitempty"`
}

type CopiedTurn struct {
	Mine    bool         `json:"mine,omitempty"`
	Quote   string       `json:"quote,omitempty"`
	Files   []CopiedFile `json:"files,omitempty"`
	Parts   []CopiedPart `json:"parts"`
	Sources []Source     `json:"sources,omitempty"`
}

type CopiedFile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image bool   `json:"image,omitempty"`
}

// CopiedPart is one of these.
type CopiedPart struct {
	Text   string      `json:"text,omitempty"` // Markdown
	Chart  string      `json:"chart,omitempty"`
	File   *CopiedFile `json:"file,omitempty"`
	Canvas string      `json:"canvas,omitempty"` // its ID
}

type CopiedCanvas struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Kind    string   `json:"kind"`
	Lang    string   `json:"lang,omitempty"`
	Content string   `json:"content"`
	Sources []Source `json:"sources,omitempty"`
}

// Copy takes a copy of the branch on screen.
func (c *Chat) Copy(ctx context.Context, conv string) (Copied, error) {
	cv, err := c.Store.Conv(ctx, conv)
	if err != nil {
		return Copied{}, err
	}
	all, err := c.Store.Messages(ctx, conv)
	if err != nil {
		return Copied{}, err
	}
	out := Copied{Title: cv.Title}
	file := func(f File) CopiedFile { return CopiedFile{f.ID, f.Name, f.Image} }
	var src []Source // a reply can cite what an earlier one found
	for _, m := range Path(all, cv.Leaf) {
		t := CopiedTurn{Mine: m.Role == "user", Quote: m.Quote}
		if m.Note != "" {
			m.Text = "*" + m.Note + ".*\n\n" + m.Text
		}
		for _, f := range c.Store.Files(ctx, m.Files) {
			t.Files = append(t.Files, file(f))
		}
		if t.Mine {
			t.Parts = []CopiedPart{{Text: m.Text}}
			out.Turns = append(out.Turns, t)
			continue
		}
		shown := []string{}
		for _, s := range m.AllSteps() {
			switch {
			case s.Kind == "text" && strings.TrimSpace(s.Text) != "":
				t.Parts = append(t.Parts, CopiedPart{Text: s.Text})
			case s.Kind == "said":
				t.Parts = append(t.Parts, CopiedPart{Text: "> " + strings.ReplaceAll(s.Text, "\n", "\n> ")})
			case s.Kind == "tool" && s.Tool != nil:
				src = append(src, s.Tool.Sources...)
				for _, ch := range s.Tool.Charts {
					t.Parts = append(t.Parts, CopiedPart{Chart: ch})
				}
				for _, f := range c.Store.Files(ctx, s.Tool.Files) {
					v := file(f)
					t.Parts = append(t.Parts, CopiedPart{File: &v})
				}
				if id := s.Tool.Doc; id != "" && s.Tool.Status == "done" && !slices.Contains(shown, id) && !strings.HasPrefix(s.Tool.Label, "Looked") {
					shown = append(shown, id)
					t.Parts = append(t.Parts, CopiedPart{Canvas: id})
				}
			}
		}
		for _, s := range src {
			if strings.Contains(m.Plain(), fmt.Sprintf("[%d]", s.N)) && !slices.ContainsFunc(t.Sources, func(o Source) bool { return o.N == s.N }) {
				t.Sources = append(t.Sources, s)
			}
		}
		out.Turns = append(out.Turns, t)
	}
	used := map[string]bool{}
	for _, t := range out.Turns {
		for _, p := range t.Parts {
			if p.Canvas == "" || used[p.Canvas] {
				continue
			}
			used[p.Canvas] = true
			a, err := c.Store.Canvas(ctx, p.Canvas)
			if errors.Is(err, ErrNotFound) {
				continue // deleted since
			} else if err != nil {
				return out, err
			}
			text, _, err := c.Store.CanvasContent(ctx, a.ID, 0)
			if err != nil {
				return out, err
			}
			kept, _ := c.Store.CanvasSources(ctx, a.ID)
			out.Canvases = append(out.Canvases, CopiedCanvas{ID: a.ID, Title: a.Title, Kind: a.Kind, Lang: a.Lang, Content: text, Sources: append(kept, src...)})
		}
	}
	return out, nil
}

// Canvas finds a canvas in the copy.
func (v Copied) Canvas(id string) (CopiedCanvas, bool) {
	for _, a := range v.Canvases {
		if a.ID == id {
			return a, true
		}
	}
	return CopiedCanvas{}, false
}

// Has says whether a picture or file belongs to the copy.
func (v Copied) Has(file string) bool {
	for _, t := range v.Turns {
		for _, f := range t.Files {
			if f.ID == file {
				return true
			}
		}
		for _, p := range t.Parts {
			if p.File != nil && p.File.ID == file || strings.Contains(p.Text, FilePrefix+file) {
				return true
			}
		}
	}
	return slices.ContainsFunc(v.Canvases, func(a CopiedCanvas) bool { return strings.Contains(a.Content, FilePrefix+file) })
}

// Markdown is the copy as one document. Charts become tables, and canvases
// follow the conversation.
func (v Copied) Markdown() string { return v.markdown(false) }

// Book is the same with its pictures in place, for Word and PDF.
func (v Copied) Book() string { return v.markdown(true) }

func (v Copied) markdown(pics bool) string {
	var b strings.Builder
	file := func(as string, f CopiedFile) {
		if pics && f.Image {
			fmt.Fprintf(&b, "![%s](%s)\n\n", f.Name, FilePrefix+f.ID)
		} else {
			fmt.Fprintf(&b, "*%s: %s*\n\n", as, f.Name)
		}
	}
	fmt.Fprintf(&b, "# %s\n", v.Title)
	for _, t := range v.Turns {
		who := "Earl"
		if !t.Mine {
			who = "Glimmer"
		}
		fmt.Fprintf(&b, "\n## %s\n\n", who)
		if t.Quote != "" {
			for _, q := range strings.Split(t.Quote, QuoteGap) {
				b.WriteString("> " + strings.ReplaceAll(strings.TrimSpace(q), "\n", "\n> ") + "\n\n")
			}
		}
		for _, f := range t.Files {
			file("Attached", f)
		}
		for _, p := range t.Parts {
			switch {
			case p.Text != "":
				b.WriteString(strings.TrimSpace(p.Text) + "\n\n")
			case p.Chart != "":
				ch := blog.ParseChart(p.Chart)
				if ch.Title != "" {
					fmt.Fprintf(&b, "**%s**\n\n", ch.Title)
				}
				b.WriteString(mdTable(ch.Rows()) + "\n\n")
			case p.File != nil:
				file("File", *p.File)
			default:
				if a, ok := v.Canvas(p.Canvas); ok {
					fmt.Fprintf(&b, "*Canvas: %s (below)*\n\n", a.Title)
				}
			}
		}
		for _, s := range t.Sources {
			fmt.Fprintf(&b, "[%d]: %s\n", s.N, s.URL)
		}
		b.WriteString("\n")
	}
	for _, a := range v.Canvases {
		fmt.Fprintf(&b, "\n---\n\n# %s\n\n", a.Title)
		switch a.Kind {
		case "markdown", "slides":
			b.WriteString(strings.TrimSpace(a.Content) + "\n")
			continue
		case "sheet":
			for _, s := range Values(Sheets(a.Content)) {
				fmt.Fprintf(&b, "**%s**\n\n%s\n\n", s.Name, mdTable(s.Rows))
			}
			continue
		}
		lang := a.Lang
		if a.Kind != "code" {
			lang = a.Kind
		}
		fence := "```"
		for strings.Contains(a.Content, fence) {
			fence += "`"
		}
		b.WriteString(fence + lang + "\n" + strings.TrimRight(a.Content, "\n") + "\n" + fence + "\n")
	}
	return strings.TrimSpace(b.String()) + "\n"
}

// ShareChat makes the public copy of a conversation, or brings the one there
// is up to date at the same address.
func (c *Chat) ShareChat(ctx context.Context, conv string) (Share, error) {
	v, err := c.Copy(ctx, conv)
	if err != nil {
		return Share{}, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return Share{}, err
	}
	s, err := c.Store.ShareOf(ctx, conv)
	if errors.Is(err, ErrNotFound) {
		if _, err = c.Store.AddShare(ctx, Share{Kind: "copy", Ref: conv, Title: v.Title, Snapshot: string(b)}); err != nil {
			return s, err
		}
		return c.Store.ShareOf(ctx, conv)
	} else if err != nil {
		return s, err
	}
	if err := c.Store.exec(ctx, `UPDATE shares SET kind = 'copy', title = ?, snapshot = ?, created_at = ? WHERE token = ?`, v.Title, string(b), c.Store.now().UnixMilli(), s.Token); err != nil {
		return s, err
	}
	return c.Store.ShareOf(ctx, conv)
}

// ShareOf is the public copy of a conversation, without its content.
func (s *Store) ShareOf(ctx context.Context, ref string) (Share, error) {
	return one(scanShare(s.db.QueryRowContext(ctx, `SELECT token, kind, ref, title, '', created_at FROM shares WHERE ref = ? ORDER BY created_at DESC LIMIT 1`, ref)))
}

// StopSharing deletes every public copy of a conversation.
func (s *Store) StopSharing(ctx context.Context, ref string) error {
	return s.exec(ctx, `DELETE FROM shares WHERE ref = ?`, ref)
}

//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
)

// ErrNotExport is returned for a file that isn't a known chat export.
var ErrNotExport = errors.New("chat: this isn't a ChatGPT, Claude or Glimmer export")

// Import adds the conversations of a ChatGPT or Claude data export, or of
// our own. data is the zip they send or the conversations.json inside it.
// Importing the same export twice changes nothing.
func (c *Chat) Import(ctx context.Context, data []byte) (int, error) {
	if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
		if err := c.restore(ctx, z, true); err != nil {
			return 0, err
		}
		found := false
		n := 0
		for _, f := range z.File {
			base := f.Name[strings.LastIndexByte(f.Name, '/')+1:]
			if !strings.HasPrefix(base, "conversations") || !strings.HasSuffix(base, ".json") {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return n, err
			}
			b, err := io.ReadAll(io.LimitReader(r, 1<<30))
			r.Close()
			if err != nil {
				return n, err
			}
			k, err := c.importJSON(ctx, b)
			if n += k; err != nil {
				return n, err
			}
			found = true
		}
		if !found {
			return 0, ErrNotExport
		}
		err := c.restore(ctx, z, false)
		c.loadHouse(ctx)
		return n, err
	}
	return c.importJSON(ctx, data)
}

type foreign struct {
	// ChatGPT
	ID          string  `json:"id"`
	ConvID      string  `json:"conversation_id"`
	Title       string  `json:"title"`
	UpdateTime  float64 `json:"update_time"`
	CreateTime  float64 `json:"create_time"`
	CurrentNode string  `json:"current_node"`
	Mapping     map[string]struct {
		Parent  string `json:"parent"`
		Message *struct {
			Author  struct{ Role string } `json:"author"`
			Create  float64               `json:"create_time"`
			Content struct {
				Type  string            `json:"content_type"`
				Parts []json.RawMessage `json:"parts"`
				Text  string            `json:"text"`
			} `json:"content"`
			Meta struct {
				Hidden bool `json:"is_visually_hidden_from_conversation"`
			} `json:"metadata"`
		} `json:"message"`
	} `json:"mapping"`
	// Claude
	UUID     string    `json:"uuid"`
	Name     string    `json:"name"`
	Updated  time.Time `json:"updated_at"`
	Messages []struct {
		UUID    string    `json:"uuid"`
		Text    string    `json:"text"`
		Sender  string    `json:"sender"`
		Created time.Time `json:"created_at"`
		Parent  string    `json:"parent_message_uuid"`
		Content []struct{ Type, Text string }
	} `json:"chat_messages"`
	// Ours
	Glimmer *Exported `json:"glimmer"`
}

// Exported is a conversation in our own export.
type Exported struct {
	Conv     Conv      `json:"conv"`
	Messages []Message `json:"messages"`
}

func (c *Chat) importJSON(ctx context.Context, data []byte) (int, error) {
	var fs []foreign
	if json.Unmarshal(data, &fs) != nil {
		return 0, ErrNotExport
	}
	n, known := 0, false
	for _, f := range fs {
		cv := Conv{}
		var ms []Message
		switch {
		case f.Glimmer != nil:
			cv, ms = f.Glimmer.Conv, f.Glimmer.Messages
			cv.Temporary = false
			if _, err := c.Store.Project(ctx, cv.ProjectID); err != nil {
				cv.ProjectID = ""
			}
			cv.Skills = slices.DeleteFunc(cv.Skills, func(id string) bool { _, err := c.Store.Skill(ctx, id); return err != nil })
		case f.Mapping != nil:
			id := f.ConvID
			if id == "" {
				id = f.ID
			}
			cv = Conv{ID: "gpt-" + id, Title: f.Title, Updated: at(max(f.UpdateTime, f.CreateTime))}
			// Nodes with nothing to show are skipped, so their children hang
			// from the nearest one that has something.
			keep := func(k string) bool {
				m := f.Mapping[k].Message
				return m != nil && !m.Meta.Hidden && (m.Author.Role == "user" || m.Author.Role == "assistant") && partsText(m.Content.Parts, m.Content.Text) != "" && (m.Content.Type == "text" || m.Content.Type == "multimodal_text" || m.Content.Type == "code")
			}
			up := func(k string) string {
				for i := 0; i < 1000 && k != "" && !keep(k); i++ {
					k = f.Mapping[k].Parent
				}
				return k
			}
			pre := cv.ID + "/"
			for k, v := range f.Mapping {
				if !keep(k) {
					continue
				}
				m := Message{ID: pre + k, ConvID: cv.ID, Role: v.Message.Author.Role, Status: "done", Created: at(v.Message.Create), Body: Body{Text: partsText(v.Message.Content.Parts, v.Message.Content.Text)}}
				if p := up(v.Parent); p != "" {
					m.Parent = pre + p
				}
				ms = append(ms, m)
			}
			if l := up(f.CurrentNode); l != "" {
				cv.Leaf = pre + l
			}
		case f.UUID != "":
			cv = Conv{ID: "claude-" + f.UUID, Title: f.Name, Updated: f.Updated}
			have := map[string]bool{}
			for _, m := range f.Messages {
				have[m.UUID] = true
			}
			last := ""
			for _, m := range f.Messages {
				text := ""
				for _, p := range m.Content {
					if p.Type == "text" {
						text += p.Text
					}
				}
				if text == "" {
					text = m.Text
				}
				v := Message{ID: cv.ID + "/" + m.UUID, ConvID: cv.ID, Parent: last, Role: "user", Status: "done", Created: m.Created, Body: Body{Text: text}}
				if m.Sender == "assistant" {
					v.Role = "assistant"
				}
				if have[m.Parent] {
					v.Parent = cv.ID + "/" + m.Parent
				}
				last = v.ID
				ms = append(ms, v)
			}
			cv.Leaf = last
		default:
			continue
		}
		known = true
		if len(ms) == 0 || cv.ID == "" {
			continue
		}
		if _, err := c.Store.Conv(ctx, cv.ID); err == nil {
			continue // already here
		}
		if cv.Title == "" {
			cv.Title = "Imported chat"
		}
		if _, err := c.Store.SaveConv(ctx, cv); err != nil {
			return n, err
		}
		for _, m := range ms {
			m.ConvID = cv.ID
			if err := c.Store.Save(ctx, m); err != nil {
				return n, err
			}
		}
		n++
	}
	if !known && len(fs) > 0 {
		return 0, ErrNotExport
	}
	return n, nil
}

func at(sec float64) time.Time {
	if sec <= 0 {
		return time.Now().UTC()
	}
	return time.UnixMilli(int64(sec * 1000)).UTC()
}

func partsText(parts []json.RawMessage, text string) string {
	var out []string
	for _, p := range parts {
		var s string
		if json.Unmarshal(p, &s) == nil && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return strings.TrimSpace(text)
	}
	return strings.Join(out, "\n\n")
}

// ExportAll writes every conversation as JSON that Import reads back.
func (c *Chat) ExportAll(ctx context.Context, w io.Writer) error {
	var cs []Conv
	for _, archived := range []bool{false, true} {
		l, err := list(ctx, c.Store, scanConv, `SELECT `+convCols+` FROM conversations WHERE temporary = 0 AND archived = ? ORDER BY updated_at DESC`, archived)
		if err != nil {
			return err
		}
		cs = append(cs, l...)
	}
	_, _ = io.WriteString(w, "[")
	for i, cv := range cs {
		ms, err := c.Store.Messages(ctx, cv.ID)
		if err != nil {
			return err
		}
		if i > 0 {
			_, _ = io.WriteString(w, ",\n")
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"glimmer": Exported{Conv: cv, Messages: ms}}); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "]\n")
	return err
}

// Branch copies a conversation up to a message into a new one.
func (c *Chat) Branch(ctx context.Context, msg string) (Conv, error) {
	m, err := c.Store.Message(ctx, msg)
	if err != nil {
		return Conv{}, err
	}
	cv, err := c.Store.Conv(ctx, m.ConvID)
	if err != nil {
		return cv, err
	}
	all, err := c.Store.Messages(ctx, cv.ID)
	if err != nil {
		return cv, err
	}
	cv.ID, cv.Title, cv.Pinned, cv.Archived, cv.Leaf, cv.Updated = newID(), clip(cv.Title, 90)+" (branch)", false, false, "", time.Time{}
	if cv, err = c.Store.SaveConv(ctx, cv); err != nil {
		return cv, err
	}
	path := Path(all, msg)
	ids := map[string]string{} // of the copies
	for _, p := range path {
		ids[p.ID] = newID()
	}
	canvases, err := c.Store.copyCanvases(ctx, m.ConvID, cv.ID, ids)
	if err != nil {
		return cv, err
	}
	for _, p := range path {
		p.ID, p.ConvID, p.Parent = ids[p.ID], cv.ID, cv.Leaf
		for i, s := range p.Steps {
			if s.Tool != nil && canvases[s.Tool.Doc] != "" {
				t := *s.Tool
				t.Doc = canvases[t.Doc]
				p.Steps[i].Tool = &t
			}
		}
		if err := c.Store.Save(ctx, p); err != nil {
			return cv, err
		}
		cv.Leaf = p.ID
	}
	return cv, c.Store.SetLeaf(ctx, cv.ID, cv.Leaf)
}

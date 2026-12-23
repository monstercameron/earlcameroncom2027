package chat

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A reply cites one of the owner's files by its name, as [report.pdf, page 3].
// It becomes a link that opens the file there.

const citeFiles = "When something you say comes from a file, say where, right after it: the file's name in square brackets with the page if it has pages, such as [report.pdf, page 3] or [notes.txt]. Earl can press it to see the place. Use the name exactly as given, and the page number from the text's own page marks.\n"

var (
	fileMark = regexp.MustCompile(`\[[^\[\]\n]*\.[A-Za-z0-9]{1,8}\b[^\[\]\n]*\]`)
	filePage = regexp.MustCompile(`(?i)^(.+?)[,:]?\s+\(?(pp?|pg|pages?|slides?)\.?\s*(\d{1,5}\b.*)$`)
	pageSpan = regexp.MustCompile(`(\d{1,5})(?:\s*(?:-|–|—|to)\s*(?:pp?\.?\s*)?(\d{1,5}))?`)
	pageMark = regexp.MustCompile(`(?m)^--- Page (\d+) ---$`)
)

// CitesFiles tells whether a text may cite files by name.
func CitesFiles(s string) bool { return fileMark.MatchString(s) }

// FileSources are files as what a text can cite.
func FileSources(files []File) []Source {
	out := make([]Source, len(files))
	for i, f := range files {
		out[i] = Source{URL: FilePrefix + f.ID, Title: f.Name}
	}
	return out
}

func fileKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.Trim(s, "\"'`*“” ")), " "))
}

// fileCite is a place in a file, and how the reply says it.
type fileCite struct {
	Source
	label string
}

// citedFiles reads the inside of a mark, which can name several files, and
// several pages of each. It is nothing unless each is one of those in by.
func citedFiles(mark string, by map[string]Source) (out []fileCite) {
	for _, one := range strings.Split(mark, ";") {
		s, ok := by[fileKey(one)]
		if ok {
			out = append(out, fileCite{s, clip(s.Title, 36)})
			continue
		}
		m := filePage.FindStringSubmatch(strings.TrimSpace(one))
		if m == nil {
			return nil
		}
		if s, ok = by[fileKey(m[1])]; !ok {
			return nil
		}
		what := "page"
		if m[2][0]|0x20 == 's' {
			what = "slide"
		}
		for i, p := range pageSpan.FindAllStringSubmatch(m[3], 12) {
			c := fileCite{s, what + " " + p[1]}
			if p[2] != "" {
				c.label = what + "s " + p[1] + "–" + p[2]
			}
			if i == 0 {
				c.label = clip(s.Title, 36) + ", " + c.label
			}
			c.URL += "#page=" + p[1]
			out = append(out, c)
		}
	}
	return out
}

// Place is where a file says something.
type Place struct {
	Page int    // from 1, or 0 for a file without pages
	Text string // the passage, if one was found
}

// PlaceIn finds what a sentence rests on in a file: on one page, or with page
// 0 anywhere.
func PlaceIn(f File, page int, said string) Place {
	marks := pageMark.FindAllStringSubmatchIndex(f.Text, -1)
	if len(marks) == 0 {
		return Place{Text: passage(said, f.Text)}
	}
	best := Place{Page: page}
	most := 1
	want := weighty(said)
	for i, m := range marks {
		n, _ := strconv.Atoi(f.Text[m[2]:m[3]])
		if page > 0 && n != page {
			continue
		}
		end := len(f.Text)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		// The lines of a page break anywhere, so go by sentences.
		for _, s := range sentences(strings.Join(strings.Fields(f.Text[m[1]:end]), " ")) {
			if k := shared(want, s); k > most {
				best, most = Place{n, clip(s, 400)}, k
			}
		}
	}
	return best
}

var sentenceEnd = regexp.MustCompile(`[.!?][)"”’]?\s+`)

func sentences(s string) (out []string) {
	at := 0
	for _, m := range sentenceEnd.FindAllStringIndex(s, -1) {
		if m[0]-at >= 20 {
			out, at = append(out, strings.TrimSpace(s[at:m[1]])), m[1]
		}
	}
	if at < len(s) {
		out = append(out, strings.TrimSpace(s[at:]))
	}
	return
}

// CiteFile reads the address of a file's citation.
func CiteFile(address string) (id string, page int) {
	u, err := url.Parse(address)
	if err != nil || !strings.HasPrefix(u.Path, FilePrefix) {
		return "", 0
	}
	page, _ = strconv.Atoi(strings.TrimPrefix(u.Fragment, "page="))
	return strings.TrimPrefix(u.Path, FilePrefix), page
}

// FilesFor are the files a message could have read, as sources: those of the
// messages before it on its branch, its own, and those of its chat's project
// and skills.
func (c *Chat) FilesFor(ctx context.Context, conv string, path []Message, m Message) []Source {
	var ids []string
	add := func(l []string) {
		for _, id := range l {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	for _, p := range append(slices.Clone(path), m) {
		add(p.Files)
		for _, s := range p.Steps {
			add(s.Files)
			if s.Tool != nil {
				add(s.Tool.Files)
			}
		}
	}
	var files []File
	if cv, err := c.Store.Conv(ctx, conv); err == nil {
		if pr, err := c.Store.Project(ctx, cv.ProjectID); err == nil {
			files = pr.Files
		}
		for _, id := range cv.Skills {
			if sk, err := c.Store.Skill(ctx, id); err == nil {
				files = append(files, sk.Files...)
			}
		}
	}
	return FileSources(append(files, c.Store.Files(ctx, ids)...)) // the newest of a name counts
}

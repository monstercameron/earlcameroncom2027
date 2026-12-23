//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Comment is a note on a passage of a canvas, by the owner or by the model.
type Comment struct {
	ID, By, Quote, Text string
	Done                bool
	Created             time.Time
}

// CellSpot is how a note says which cells of a sheet it is about.
var CellSpot = regexp.MustCompile(`^Cells? [A-Z]{1,3}[1-9]\d{0,6}(:[A-Z]{1,3}[1-9]\d{0,6})? of the sheet “[^”]*”$`)

func (s *Store) Comments(ctx context.Context, canvas string) ([]Comment, error) {
	return list(ctx, s, func(r row) (c Comment, err error) {
		var at int64
		err = r.Scan(&c.ID, &c.By, &c.Quote, &c.Text, &c.Done, &at)
		c.Created = ms(at)
		return c, err
	}, `SELECT id, by, quote, text, done, created_at FROM canvas_comments WHERE canvas_id = ? ORDER BY created_at`, canvas)
}

func (s *Store) AddComment(ctx context.Context, canvas string, c Comment) (string, error) {
	c.ID = newID()
	return c.ID, s.exec(ctx, `INSERT INTO canvas_comments (id, canvas_id, by, quote, text, created_at) VALUES (?,?,?,?,?,?)`, c.ID, canvas, c.By, c.Quote, c.Text, s.now().UnixMilli())
}

func (s *Store) SettleComment(ctx context.Context, id string, done bool) error {
	return s.exec(ctx, `UPDATE canvas_comments SET done = ? WHERE id = ?`, done, id)
}

func (s *Store) DeleteComment(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM canvas_comments WHERE id = ?`, id)
}

// OwnCanvas makes a canvas for the owner: a new document, a copy of another,
// or something from a reply. conv may be "".
func (s *Store) OwnCanvas(ctx context.Context, conv, title, kind, lang, content string) (Canvas, error) {
	if !slices.Contains(Kinds, kind) {
		kind = "markdown"
	}
	title = strings.TrimSpace(clip(title, 120))
	if title == "" {
		title = "Untitled"
	}
	slug := slugify(title)
	if slug == "" {
		slug = "canvas"
	}
	base := slug
	for n := 2; conv != ""; n++ {
		if _, err := s.CanvasBySlug(ctx, conv, slug); errors.Is(err, ErrNotFound) {
			break
		} else if err != nil {
			return Canvas{}, err
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	a, _, err := s.PutCanvas(ctx, Canvas{ConvID: conv, Slug: slug, Kind: kind, Title: title, Lang: lang}, content, "")
	return a, err
}

// Rewrite replaces a passage of a message, exactly as it is written there:
// the owner edited a draft or a block of code in a reply.
func (c *Chat) Rewrite(ctx context.Context, id, old, now string) error {
	m, err := c.Store.Message(ctx, id)
	if err != nil {
		return err
	}
	if m.Status == "running" {
		return ErrBusy
	}
	old, now = strings.TrimRight(old, "\n"), strings.TrimRight(now, "\n")
	if strings.TrimSpace(old) == "" {
		return ErrNotFound
	}
	for i, s := range m.Steps {
		if s.Kind == "text" && strings.Contains(s.Text, old) {
			m.Steps = slices.Clone(m.Steps)
			m.Steps[i].Text = strings.Replace(s.Text, old, now, 1)
			return c.Store.Save(ctx, m)
		}
	}
	return ErrNotFound
}

// ---- Editing a document a block at a time ---------------------------------------------------------

// Parts are the Markdown of each block that Blocks draws, in the same order.
// An editor keeps the parts nobody touched as they were written.
func Parts(src string) []string {
	b := []byte(src)
	doc := md.Parser().Parse(text.NewReader(b), parser.WithContext(parser.NewContext()))
	var at []int
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		var buf bytes.Buffer
		if md.Renderer().Render(&buf, b, n) != nil || strings.TrimSpace(buf.String()) == "" {
			continue // Blocks leaves it out too
		}
		p := start(n)
		if p < 0 {
			return nil
		}
		p = bytes.LastIndexByte(b[:min(p, len(b))], '\n') + 1
		if len(at) > 0 && p <= at[len(at)-1] {
			return nil
		}
		at = append(at, p)
	}
	out := make([]string, len(at))
	for i, p := range at {
		if i == 0 {
			p = 0
		}
		end := len(b)
		if i+1 < len(at) {
			end = at[i+1]
		}
		out[i] = strings.Trim(string(b[p:end]), "\n")
	}
	return out
}

func start(n ast.Node) int {
	if p := n.Pos(); p >= 0 {
		return p
	}
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		return n.Lines().At(0).Start
	}
	if c := n.FirstChild(); c != nil {
		return start(c)
	}
	return -1
}

// ---- Passages --------------------------------------------------------------------------------------

var citeMark = regexp.MustCompile(`\[(\d{1,3})\]`)

// quote finds, for every source a reply cites, the passage it seems to rely
// on: the one that shares the most words with the sentence before the
// number. It shows on the citation's card.
func quote(m *Message, before []Message) {
	pages := map[int]string{}
	add := func(m Message) {
		for _, s := range m.Steps {
			if s.Tool != nil && s.Tool.Name == "read_page" && len(s.Tool.Sources) == 1 {
				_, body, _ := strings.Cut(s.Tool.Result, "\n\n")
				pages[s.Tool.Sources[0].N] = body
			}
		}
	}
	for _, b := range before {
		add(b)
	}
	add(*m)
	if len(pages) == 0 {
		return
	}
	found := map[int]string{}
	for _, s := range m.Steps {
		if s.Kind != "text" {
			continue
		}
		for _, at := range citeMark.FindAllStringSubmatchIndex(s.Text, -1) {
			n := 0
			_, _ = fmt.Sscan(s.Text[at[2]:at[3]], &n)
			page := pages[n]
			if page == "" || found[n] != "" {
				continue
			}
			said := s.Text[:at[0]]
			said = said[strings.LastIndexAny(strings.TrimRight(said, ".!? "), ".!?\n")+1:]
			found[n] = passage(said, page)
		}
	}
	for i, s := range m.Steps {
		if s.Tool == nil || len(s.Tool.Sources) != 1 || found[s.Tool.Sources[0].N] == "" || s.Tool.Name != "read_page" {
			continue
		}
		t := *s.Tool
		t.Sources = slices.Clone(t.Sources)
		t.Sources[0].Quote = found[t.Sources[0].N]
		m.Steps = slices.Clone(m.Steps)
		m.Steps[i].Tool = &t
	}
}

// weighty are the words of a sentence that say what it is about.
func weighty(said string) map[string]bool {
	want := map[string]bool{}
	for _, w := range words(said) {
		if len(w) > 3 || strings.ContainsAny(w, "0123456789") {
			want[w] = true
		}
	}
	return want
}

// shared counts those of the words that a passage has too.
func shared(want map[string]bool, p string) (n int) {
	seen := map[string]bool{}
	for _, w := range words(p) {
		if want[w] && !seen[w] {
			seen[w] = true
			n++
			if strings.ContainsAny(w, "0123456789") {
				n++ // a figure says more than a word
			}
		}
	}
	return n
}

func passage(said, page string) string {
	want := weighty(said)
	best, most := "", 1
	for _, p := range strings.Split(page, "\n") {
		if p = strings.TrimSpace(p); len(p) < 20 {
			continue
		}
		if n := shared(want, p); n > most {
			best, most = p, n
		}
	}
	return clip(PlainText(best), 320)
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
	})
}

// ---- Looking into a file ---------------------------------------------------------------------------

// Peek is a file to look at without downloading it: as rendered blocks, or
// as so many pages of a PDF (PDFPage draws them).
type Peek struct {
	Blocks []string
	Pages  int
}

func (c *Chat) Peek(ctx context.Context, f File) (Peek, error) {
	data, err := os.ReadFile(c.Store.Blob(f))
	if err != nil {
		return Peek{}, err
	}
	ext := strings.ToLower(path.Ext(f.Name))
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		n, err := pdfPages(data)
		return Peek{Pages: n}, err
	}
	cut := func(s string) string { return clip(s, 200_000) }
	switch ext {
	case ".zip", ".tgz", ".gz", ".tar":
		return Peek{Blocks: []string{CodeHTML("", cut(f.Text))}}, nil
	case ".xlsx", ".xlsm", ".xls", ".ods", ".docx", ".doc", ".pptx", ".odt", ".odp", ".epub", ".eml", ".msg", ".ipynb", ".md", ".markdown":
		return Peek{Blocks: Blocks(cut(f.Text), nil)}, nil
	case ".csv", ".tsv":
		s := string(data)
		if ext == ".tsv" {
			s = strings.ReplaceAll(s, "\t", ",")
		}
		rows := Sheets(clip(s, 400_000))[0].Rows
		return Peek{Blocks: Blocks(mdTable(rows[:min(len(rows), 1000)]), nil)}, nil
	}
	return Peek{Blocks: []string{CodeHTML(strings.TrimPrefix(ext, "."), cut(f.Text))}}, nil
}

func withPDF[T any](data []byte, fn func(in pdfDoc) (T, error)) (T, error) {
	var zero T
	pool, err := pdfs()
	if err != nil {
		return zero, err
	}
	in, err := pool.GetInstance(time.Minute)
	if err != nil {
		return zero, err
	}
	defer in.Close()
	doc, err := in.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return zero, errors.New("chat: the PDF can't be opened; it may need a password")
	}
	defer in.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	return fn(pdfDoc{in, doc.Document})
}

func pdfPages(data []byte) (int, error) {
	return withPDF(data, func(d pdfDoc) (int, error) {
		n, err := d.in.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.doc})
		if err != nil {
			return 0, err
		}
		return n.PageCount, nil
	})
}

// PDFPage draws a page, counted from 0, as a JPEG.
func PDFPage(data []byte, page, dpi int) ([]byte, error) {
	return withPDF(data, func(d pdfDoc) ([]byte, error) {
		r, err := d.in.RenderPageInDPI(&requests.RenderPageInDPI{DPI: dpi, Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.doc, Index: page}}})
		if err != nil {
			return nil, ErrNotFound
		}
		defer r.Cleanup()
		var b bytes.Buffer
		err = jpeg.Encode(&b, r.Result.Image, &jpeg.Options{Quality: 82})
		return b.Bytes(), err
	})
}

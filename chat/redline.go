//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// Tracked changes in Word files: a canvas with what changed marked, and a
// review of a file that somebody else wrote.

// tracked numbers the changes in a file and says whose they are.
type tracked struct {
	by string
	at time.Time
	n  int
}

func (t *tracked) attrs() string {
	t.n++
	return fmt.Sprintf(` w:id="%d" w:author="%s" w:date="%s"`, 90000+t.n, esc(t.by), t.at.UTC().Format("2006-01-02T15:04:05Z"))
}

// sign marks a paragraph or a row as come or gone.
func (t *tracked) sign(op byte) string {
	switch op {
	case '+':
		return `<w:ins` + t.attrs() + `/>`
	case '-':
		return `<w:del` + t.attrs() + `/>`
	}
	return ""
}

// around marks runs.
func (t *tracked) around(op byte, runs string) string {
	switch op {
	case '+':
		return `<w:ins` + t.attrs() + `>` + runs + `</w:ins>`
	case '-':
		return `<w:del` + t.attrs() + `>` + runs + `</w:del>`
	}
	return runs
}

func signed(l []span, op byte) []span {
	out := slices.Clone(l)
	for i := range out {
		out[i].Op = op
	}
	return out
}

// DocxChanges is a Word document whose tracked changes lead from one text to
// the other.
func DocxChanges(title, was, now string, pics Pics) []byte {
	return docxOf(title, compared(flow(was), flow(now)), pics)
}

// compared is the paragraphs of both, the changed ones with their words
// marked.
func compared(was, now []para) (out []para) {
	keys := func(l []para) string {
		var b strings.Builder
		for i, p := range l {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(strings.ReplaceAll(fmt.Sprint(p.Kind, p.Level, p.List > 0, p.Runs, p.Rows, p.Pic, p.Done != nil && *p.Done), "\n", "\x00"))
		}
		return b.String()
	}
	if len(was) == 0 || len(now) == 0 {
		for _, p := range was {
			p.Op = '-'
			out = append(out, p)
		}
		for _, p := range now {
			p.Op = '+'
			out = append(out, p)
		}
		return
	}
	i, j := 0, 0
	for _, part := range textdiff.Parts(keys(was), keys(now)) {
		if part.Same {
			out = append(out, now[j:j+len(part.Now)]...)
			i, j = i+len(part.Old), j+len(part.Now)
			continue
		}
		old, new := was[i:i+len(part.Old)], now[j:j+len(part.Now)]
		i, j = i+len(part.Old), j+len(part.Now)
		for k, p := range new {
			for len(old) > 0 && !slices.ContainsFunc(new[k:], func(n para) bool { return alike(old[0], n) }) {
				old[0].Op = '-'
				out, old = append(out, old[0]), old[1:]
			}
			at := slices.IndexFunc(old, func(o para) bool { return alike(o, p) })
			if at < 0 {
				p.Op = '+'
				out = append(out, p)
				continue
			}
			for _, o := range old[:at] {
				o.Op = '-'
				out = append(out, o)
			}
			p.Runs = comparedRuns(old[at].Runs, p.Runs)
			out, old = append(out, p), old[at+1:]
		}
		for _, o := range old {
			o.Op = '-'
			out = append(out, o)
		}
	}
	return
}

// alike says whether a paragraph is another one, changed a little.
func alike(a, b para) bool {
	if a.Kind != b.Kind || a.Kind == "table" || a.Kind == "pic" || a.Kind == "rule" {
		return false
	}
	x, y := a.text(), b.text()
	same := 0
	for _, l := range textdiff.Words(x, y) {
		if l.Op == ' ' {
			same += len(strings.TrimSpace(l.Text))
		}
	}
	return same*3 >= max(len(x), len(y))
}

func comparedRuns(was, now []span) (out []span) {
	take := func(l *[]span, n int, op byte) {
		for n > 0 && len(*l) > 0 {
			s := (*l)[0]
			if len(s.Text) > n {
				(*l)[0].Text, s.Text = s.Text[n:], s.Text[:n]
			} else {
				*l = (*l)[1:]
			}
			n -= len(s.Text)
			s.Op = op
			out = append(out, s)
		}
	}
	skip := func(l *[]span, n int) {
		for n > 0 && len(*l) > 0 {
			if len((*l)[0].Text) > n {
				(*l)[0].Text = (*l)[0].Text[n:]
				return
			}
			n -= len((*l)[0].Text)
			*l = (*l)[1:]
		}
	}
	a, b := slices.Clone(was), slices.Clone(now)
	for _, l := range textdiff.Words(spanText(was), spanText(now)) {
		switch l.Op {
		case '-':
			take(&a, len(l.Text), '-')
		case '+':
			take(&b, len(l.Text), '+')
		default:
			skip(&a, len(l.Text))
			take(&b, len(l.Text), 0)
		}
	}
	return
}

// ---- A review of a file -----------------------------------------------------------------------------

var (
	wordPara = regexp.MustCompile(`(?s)<w:p(?: [^>]*)?>.*?</w:p>`)
	wordPart = regexp.MustCompile(`(?s)<w:del(?: [^>]*)?>.*?</w:del>|<w:r(?: [^>]*)?>.*?</w:r>`)
	runLook  = regexp.MustCompile(`(?s)<w:rPr>.*?</w:rPr>`)
	runOnly  = regexp.MustCompile(`(?s)^<w:r(?: [^>]*)?>\s*(?:<w:rPr>.*?</w:rPr>|<w:rPr/>)?\s*<w:t(?: [^>]*)?>([^<]*)</w:t>\s*</w:r>$`)
	lastID   = regexp.MustCompile(`<w:comment [^>]*w:id="(\d+)"`)
)

// reviewDocx changes words in a Word file as tracked changes, and puts
// remarks in the margin beside words. It returns how many of both it made.
func reviewDocx(data []byte, changes, remarks map[string]string, by string, at time.Time) ([]byte, int, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, 0, ErrFileKind
	}
	read := func(name string) string {
		r, err := z.Open(name)
		if err != nil {
			return ""
		}
		defer r.Close()
		b, _ := io.ReadAll(io.LimitReader(r, 100<<20))
		return string(b)
	}
	doc := strings.ReplaceAll(read("word/document.xml"), "<w:lastRenderedPageBreak/>", "")
	if doc == "" {
		return nil, 0, ErrFileKind
	}
	marks := &tracked{by: by, at: at}
	made := 0
	first := 0
	notes := read("word/comments.xml")
	for _, m := range lastID.FindAllStringSubmatch(notes, -1) {
		first = max(first, number(m[1])+1)
	}
	var added strings.Builder
	var missed []string
	order, found := longFirst(changes), map[string]int{}
	doc = wordPara.ReplaceAllStringFunc(doc, func(p string) string { return trackIn(p, order, changes, marks, found) })
	for _, old := range order {
		if made += found[old]; found[old] == 0 {
			missed = append(missed, old)
		}
	}
	for _, words := range longFirst(remarks) {
		hit := false
		doc = wordPara.ReplaceAllStringFunc(doc, func(p string) string {
			if hit {
				return p
			}
			id := fmt.Sprint(first)
			s, ok := remarkIn(p, words, id)
			if hit = ok; ok {
				first++
				fmt.Fprintf(&added, `<w:comment w:id="%s" w:author="%s" w:date="%s" w:initials="G"><w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p></w:comment>`, id, esc(by), at.UTC().Format("2006-01-02T15:04:05Z"), strings.ReplaceAll(esc(remarks[words]), "&#xA;", `</w:t><w:br/><w:t xml:space="preserve">`))
			}
			return s
		})
		if hit {
			made++
		} else {
			missed = append(missed, words)
		}
	}
	if len(missed) > 0 {
		return nil, 0, errors.New("these words aren't in the file in one paragraph, exactly like that: “" + strings.Join(missed, "”, “") + "”")
	}
	new := map[string]string{"word/document.xml": doc}
	if added.Len() > 0 {
		if notes != "" {
			new["word/comments.xml"] = strings.Replace(notes, "</w:comments>", added.String()+"</w:comments>", 1)
		} else {
			new["word/comments.xml"] = xmlHead + `<w:comments xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` + added.String() + `</w:comments>`
			new["[Content_Types].xml"] = strings.Replace(read("[Content_Types].xml"), "</Types>", `<Override PartName="/word/comments.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.comments+xml"/></Types>`, 1)
			new["word/_rels/document.xml.rels"] = strings.Replace(read("word/_rels/document.xml.rels"), "</Relationships>", `<Relationship Id="rIdGlimmerNotes" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/comments" Target="comments.xml"/></Relationships>`, 1)
		}
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range z.File {
		if text, ok := new[f.Name]; ok {
			delete(new, f.Name)
			o, err := w.Create(f.Name)
			if err == nil {
				_, err = io.WriteString(o, text)
			}
			if err != nil {
				return nil, 0, err
			}
		} else if err := w.Copy(f); err != nil {
			return nil, 0, err
		}
	}
	for name, text := range new {
		if o, err := w.Create(name); err == nil {
			_, _ = io.WriteString(o, text)
		}
	}
	err = w.Close()
	return b.Bytes(), made, err
}

// piece is a run of a paragraph whose text can be split.
type piece struct {
	from, to   int // in the paragraph's XML
	look, text string
	at         int // of the text, in the paragraph's
}

func pieces(p string) (l []piece, all string) {
	for _, m := range wordPart.FindAllStringIndex(p, -1) {
		x := p[m[0]:m[1]]
		if strings.HasPrefix(x, "<w:del") {
			continue
		}
		if t := runOnly.FindStringSubmatch(x); t != nil {
			s := stdhtml.UnescapeString(t[1])
			l = append(l, piece{m[0], m[1], runLook.FindString(x), s, len(all)})
			all += s
		} else if strings.Contains(x, "<w:t") { // it has a tab or a picture in it, so it stays whole
			all += "\uFFFC"
		}
	}
	return
}

func run(look, tag, text string) string {
	if text == "" {
		return ""
	}
	return `<w:r>` + look + `<` + tag + ` xml:space="preserve">` + esc(text) + `</` + tag + `></w:r>`
}

// longFirst are the words to change, longer ones first, so that a short one
// can't break them up.
func longFirst(m map[string]string) (l []string) {
	for k := range m {
		if strings.TrimSpace(k) != "" {
			l = append(l, k)
		}
	}
	slices.SortFunc(l, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	return
}

type spot struct {
	at  int
	old string
}

// spots are the places of words in a text, in order. They are all looked for
// in the text as it was: what one change puts in, another doesn't touch.
func spots(text string, words []string) (l []spot) {
	for _, old := range words {
		for from := 0; ; {
			i := strings.Index(text[from:], old)
			if i < 0 {
				break
			}
			at := from + i
			if j := slices.IndexFunc(l, func(s spot) bool { return at < s.at+len(s.old) && s.at < at+len(old) }); j >= 0 {
				_, size := utf8.DecodeRuneInString(text[at:])
				from = at + size
				continue
			}
			l = append(l, spot{at, old})
			from = at + len(old)
		}
	}
	slices.SortFunc(l, func(a, b spot) int { return a.at - b.at })
	return
}

// trackIn makes the changes that a paragraph has a place for, and counts them.
func trackIn(p string, words []string, changes map[string]string, marks *tracked, found map[string]int) string {
	l, all := pieces(p)
	hits := spots(all, words)
	if len(hits) == 0 {
		return p
	}
	// Only the words that differ are marked.
	type cut struct {
		at, end int
		put     string
	}
	var cuts []cut
	for _, s := range hits {
		found[s.old]++
		at, h := s.at, s.at
		for _, d := range textdiff.Words(s.old, changes[s.old]) {
			switch d.Op {
			case '-':
				cuts = append(cuts, cut{at, at + len(d.Text), ""})
				at += len(d.Text)
			case '+':
				if n := len(cuts); n > 0 && cuts[n-1].end == at && cuts[n-1].put == "" && cuts[n-1].at >= h {
					cuts[n-1].put = d.Text
				} else {
					cuts = append(cuts, cut{at, at, d.Text})
				}
			default:
				at += len(d.Text)
			}
		}
	}
	return rebuild(p, l, func(s piece) string {
		var b strings.Builder
		pos := s.at
		end := s.at + len(s.text)
		for _, c := range cuts {
			lo, hi := max(c.at, pos), min(c.end, end)
			// What comes in goes after the last letter that goes, or where it
			// belongs, in the run that has the letter before it.
			here := c.put != "" && c.end > s.at && c.end <= end || c.put != "" && c.end == 0 && s.at == 0
			if hi <= lo && !here {
				continue
			}
			if hi > lo {
				b.WriteString(run(s.look, "w:t", s.text[pos-s.at:lo-s.at]))
				b.WriteString(marks.around('-', run(s.look, "w:delText", s.text[lo-s.at:hi-s.at])))
				pos = hi
			} else if c.end > pos {
				b.WriteString(run(s.look, "w:t", s.text[pos-s.at:c.end-s.at]))
				pos = c.end
			}
			if here {
				b.WriteString(marks.around('+', run(s.look, "w:t", c.put)))
			}
		}
		b.WriteString(run(s.look, "w:t", s.text[pos-s.at:]))
		return b.String()
	})
}

func rebuild(p string, l []piece, fn func(piece) string) string {
	var b strings.Builder
	at := 0
	for _, s := range l {
		b.WriteString(p[at:s.from])
		if s.text != "" {
			b.WriteString(fn(s))
		}
		at = s.to
	}
	return b.String() + p[at:]
}

// remarkIn puts the marks of a remark around words of a paragraph.
func remarkIn(p, words, id string) (string, bool) {
	l, all := pieces(p)
	from := strings.Index(all, words)
	if from < 0 {
		return p, false
	}
	to := from + len(words)
	begun, ended := false, false
	return rebuild(p, l, func(s piece) string {
		end := s.at + len(s.text)
		var b strings.Builder
		pos := s.at
		if !begun && from >= s.at && from < end {
			b.WriteString(run(s.look, "w:t", s.text[:from-s.at]) + `<w:commentRangeStart w:id="` + id + `"/>`)
			begun, pos = true, from
		}
		if begun && !ended && to <= end {
			b.WriteString(run(s.look, "w:t", s.text[pos-s.at:to-s.at]) + `<w:commentRangeEnd w:id="` + id + `"/><w:r><w:commentReference w:id="` + id + `"/></w:r>`)
			ended, pos = true, to
		}
		return b.String() + run(s.look, "w:t", s.text[pos-s.at:])
	}), true
}

// remarks are the comments in a Word file, with the words they are about.
func (o *officeZip) remarks() (out []Comment) {
	said := map[string]Comment{}
	var order []string
	o.part("word/comments.xml").walk(func(n *leafNode) bool {
		if n.name != "comment" {
			return true
		}
		var b strings.Builder
		n.walk(func(k *leafNode) bool {
			switch k.name {
			case "t":
				b.WriteString(k.text)
			case "p", "br":
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
			}
			return true
		})
		by := cmp.Or(n.val("author"), "Someone")
		if t := strings.TrimSpace(b.String()); t != "" {
			said[n.val("id")] = Comment{By: "owner", Text: clip(by+": "+t, 4000)}
			order = append(order, n.val("id"))
		}
		return false
	})
	if len(said) == 0 {
		return nil
	}
	open, words := map[string]bool{}, map[string]string{}
	o.part("word/document.xml").walk(func(n *leafNode) bool {
		switch n.name {
		case "commentRangeStart":
			open[n.val("id")] = true
		case "commentRangeEnd":
			delete(open, n.val("id"))
		case "del", "moveFrom":
			return false
		case "t":
			for id := range open {
				words[id] += n.text
			}
		}
		return true
	})
	for _, id := range order {
		c := said[id]
		c.Quote = clip(strings.TrimSpace(words[id]), 500)
		out = append(out, c)
	}
	return out[:min(len(out), 200)]
}

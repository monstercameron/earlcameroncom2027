//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A chat can grow past what the model reads at once. Before that happens its
// beginning is summed up, and the summary stands in for it from then on. The
// messages themselves stay as they were.

// longPrompt is about how many characters a prompt can have before that.
var longPrompt = 900_000

// Brief stands in for a conversation's messages up to and including Upto.
type Brief struct {
	Upto string `json:"upto"`
	Text string `json:"text"`
}

func (s *Store) Brief(ctx context.Context, conv string) Brief {
	var b Brief
	var raw string
	_ = s.db.QueryRowContext(ctx, `SELECT brief FROM conversations WHERE id = ?`, conv).Scan(&raw)
	_ = json.Unmarshal([]byte(raw), &b)
	return b
}

func size(msgs []ChatMsg) int {
	n := 0
	for _, m := range msgs {
		switch v := m.Content.(type) {
		case string:
			n += len(v)
		case []any:
			for _, p := range v {
				if p, ok := p.(map[string]any); ok {
					if s, ok := p["text"].(string); ok {
						n += len(s)
					} else {
						n += 6000 // what a picture costs, whatever its bytes
					}
				}
			}
		}
		for _, k := range m.ToolCalls {
			n += len(k.Function.Arguments)
		}
	}
	return n
}

// tooLong tells whether the model refused a prompt for its length.
func tooLong(err error) bool {
	var api *APIError
	if !errors.As(err, &api) {
		return false
	}
	m := strings.ToLower(api.Message)
	return strings.Contains(m, "context") && (strings.Contains(m, "length") || strings.Contains(m, "window") || strings.Contains(m, "exceed") || strings.Contains(m, "too long") || strings.Contains(m, "size"))
}

// compact sums up all but the last few messages of a path. It returns false
// if there is nothing to be gained.
func (c *Chat) compact(ctx context.Context, conv string, path []Message) (bool, error) {
	const keep = 6
	old, from := c.Store.Brief(ctx, conv), 0
	if i := slices.IndexFunc(path, func(m Message) bool { return m.ID == old.Upto }); i >= 0 {
		from = i + 1
	} else {
		old = Brief{}
	}
	to := len(path) - keep
	for to > 0 && to < len(path) && path[to].Role != "user" { // what follows starts with a question
		to--
	}
	if to <= from {
		return false, nil
	}
	const room = 160_000
	each := max(1500, room/(to-from))
	var b strings.Builder
	if old.Text != "" {
		b.WriteString("Summary of what came before:\n" + old.Text + "\n\n")
	}
	for _, m := range path[from:to] {
		who := "Earl"
		if m.Role != "user" {
			who = "Glimmer"
		}
		text := m.Plain()
		for _, s := range m.Steps {
			if s.Tool != nil && s.Tool.Label != "" {
				text += "\n(" + s.Tool.Label + ")"
			}
			if s.Kind == "said" {
				text += "\n(Earl added meanwhile: " + s.Text + ")"
			}
		}
		b.WriteString("## " + who + "\n" + clip(text, each) + "\n\n")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	t, err := c.Model.Ask(ctx, "low", "You sum up the beginning of a long conversation so that it can go on without it. Keep everything later messages might rely on: what Earl wants and has decided, facts, numbers, names, addresses, code that is still in use, the names of documents and files, what was tried, and what is still open. Leave out small talk. "+
		"Write plain notes under short headings, 1,200 words at most.", b.String(), 5000)
	if err != nil {
		return false, err
	}
	if t == "" {
		return false, errors.New("the summary came out empty")
	}
	return true, c.Store.set(ctx, conv, "brief", toJSON(Brief{Upto: path[to-1].ID, Text: t}))
}

// lighten cuts down what earlier tools of the same reply returned, all but
// the last few, when a prompt has grown too long.
func lighten(msgs []ChatMsg) {
	seen := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "tool" {
			continue
		}
		if seen++; seen <= 4 {
			continue
		}
		if s, ok := msgs[i].Content.(string); ok && len(s) > 3000 {
			msgs[i].Content = clip(s, 2500) + "\n[The rest was left out to save room. Call the tool again if you need it.]"
		}
	}
}

// ---- Long files ----------------------------------------------------------------------

// shelfRoom is about how many characters of files a prompt holds. Past that
// the model gets the beginning of each file, and looks things up in the rest.
var shelfRoom = 400_000

// show is a file as the model reads it.
func (t *toolSet) showFile(f File) string {
	if len(f.Text) <= t.room {
		t.room -= len(f.Text)
		return fileText(f)
	}
	t.big = true
	n := len([]rune(f.Text))
	f.Text = clip(f.Text, 1500) + fmt.Sprintf("\n[This is the beginning of %d characters. Find things in the rest with search_files, or read on with read_file.]", n)
	return fileText(f)
}

// byName finds one of the files in reach, the newest of that name.
func (t *toolSet) byName(name string) (File, bool) {
	for _, same := range []func(a, b string) bool{func(a, b string) bool { return a == b }, strings.EqualFold, func(a, b string) bool { return strings.Contains(strings.ToLower(a), strings.ToLower(b)) }} {
		for i := len(t.files) - 1; i >= 0; i-- {
			if name != "" && same(t.files[i].Name, name) {
				return t.files[i], true
			}
		}
	}
	return File{}, false
}

func (t *toolSet) fileNames() string {
	var out []string
	for _, f := range t.files {
		if !slices.Contains(out, f.Name) {
			out = append(out, f.Name)
		}
	}
	return strings.Join(out, ", ")
}

// searchFiles finds the passages that match best in the files in reach.
func (t *toolSet) searchFiles(q, name string) (string, error) {
	const span = 1200
	type hit struct {
		file  string
		at    int
		text  string
		score float64
	}
	var words []string
	for _, w := range searchWords(strings.ToLower(q)) {
		if !slices.Contains(smallWords, w) && !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return "", errors.New("give the words to look for")
	}
	var hits []hit
	in := make([]int, len(words)) // passages with each word
	var tf [][]int
	seen := map[string]bool{}
	for _, f := range t.files {
		if f.Image || seen[f.ID] || name != "" && !strings.EqualFold(f.Name, name) {
			continue
		}
		seen[f.ID] = true
		r := []rune(f.Text)
		for at := 0; at < len(r); at += span * 3 / 4 {
			text := string(r[at:min(at+span, len(r))])
			low, n, any := strings.ToLower(text), make([]int, len(words)), false
			for i, w := range words {
				if n[i] = strings.Count(low, w); n[i] > 0 {
					in[i]++
					any = true
				}
			}
			if any {
				hits, tf = append(hits, hit{innerAt(f, r, at), at, text, 0}), append(tf, n)
			}
			if at+span >= len(r) {
				break
			}
		}
	}
	for i := range hits {
		for j, n := range tf[i] {
			if n > 0 { // rare words count for more, and repeating one adds little
				hits[i].score += (1 + float64(len(hits))/float64(in[j])) * float64(n) / (float64(n) + 1.5)
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.score > b.score {
			return -1
		} else if a.score < b.score {
			return 1
		}
		return 0
	})
	if len(hits) == 0 {
		return "Nothing in the files has those words. The files are: " + t.fileNames(), nil
	}
	var b strings.Builder
	for _, h := range hits[:min(len(hits), 8)] {
		fmt.Fprintf(&b, "## %s, from character %d\n%s\n\n", h.file, h.at, strings.TrimSpace(h.text))
	}
	return b.String(), nil
}

func (t *toolSet) readFile(name string, from int) (string, error) {
	f, ok := t.byName(name)
	if f.Name != name {
		text, in, err := t.inArchive(name)
		if err != nil {
			return "", err
		}
		if in {
			f, ok = File{Name: name, Text: text}, true
		}
	}
	if !ok || f.Image {
		return "", errors.New("there is no such file; there are: " + t.fileNames())
	}
	const most = 40_000
	r := []rune(f.Text)
	from = min(max(from, 0), len(r))
	to := min(from+most, len(r))
	out := string(r[from:to])
	if to < len(r) {
		out += fmt.Sprintf("\n[%d of %d characters. Read on with from set to %d.]", to, len(r), to)
	}
	return out, nil
}

//go:build !js || !wasm

package chat

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Searching what was said.

func searchWords(q string) []string {
	return strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) })
}

// matchAll finds messages with every word; the last may be the start of one.
func matchAll(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return `"` + strings.Join(words, `" "`) + `"*`
}

// matchAny finds messages with some of the words that say what is meant, for
// questions as people ask them.
func matchAny(words []string) string {
	var keep []string
	for _, w := range words {
		if !slices.Contains(smallWords, strings.ToLower(w)) {
			keep = append(keep, `"`+w+`"*`)
		}
	}
	return strings.Join(keep, " OR ")
}

var smallWords = strings.Fields(`a an and are as at be been but by can did do does for from had has have how i in is it its me my of on or our s so t that the their them then there these they this to us was we were what when where which who why will with would you your about tell said say talk talked chat
	al como con cuando de del donde el ella en es esa ese eso esta este esto fue ha la las le lo los más me mi mis muy no nos o para pero por porque que qué se sin sobre su sus te tu un una y ya yo dime dijiste hablamos`)

// Hit is a message that matches a search. Text is the passage around the
// match, which is between \x02 and \x03.
type Hit struct {
	Conv, Title, Msg, Role, Text string
	Archived                     bool
	At                           time.Time
}

// Search finds messages, the best match first: those with every word, or,
// when loose, any of them.
func (s *Store) Search(ctx context.Context, q string, loose bool, limit int) ([]Hit, error) {
	return s.search(ctx, q, loose, limit, "1")
}

func (s *Store) search(ctx context.Context, q string, loose bool, limit int, cond string, args ...any) ([]Hit, error) {
	words := searchWords(q)
	match := matchAll(words)
	if match == "" {
		return []Hit{}, nil
	}
	find := func(match string) ([]Hit, error) {
		return list(ctx, s, func(r scanner) (Hit, error) {
			var h Hit
			var at int64
			err := r.Scan(&h.Conv, &h.Title, &h.Msg, &h.Role, &h.Text, &h.Archived, &at)
			h.At = time.UnixMilli(at).UTC()
			return h, err
		}, `SELECT c.id, c.title, m.id, m.role, snippet(messages_fts, 0, char(2), char(3), '…', 24), c.archived, m.created_at
			FROM messages_fts JOIN messages m ON m.id = messages_fts.msg_id JOIN conversations c ON c.id = messages_fts.conv_id
			WHERE messages_fts MATCH ? AND c.temporary = 0 AND c.locked = 0 AND `+cond+` ORDER BY bm25(messages_fts), m.created_at DESC LIMIT ?`, append(append([]any{match}, args...), limit)...)
	}
	out, err := find(match)
	if any := matchAny(words); err == nil && loose && len(out) < 3 && any != "" {
		return find(any)
	}
	return out, err
}

// pastChats is a search as the model reads it: the messages that match, with
// the ones around them, by chat.
func (c *Chat) pastChats(ctx context.Context, q, here, scope string) (string, error) {
	hits, err := c.Store.search(ctx, q, true, 60, inScope, scope)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	var seen []string
	for _, h := range hits {
		if h.Conv == here || slices.Contains(seen, h.Conv) || len(seen) == 6 {
			continue
		}
		seen = append(seen, h.Conv)
		all, err := c.Store.Messages(ctx, h.Conv)
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "## %s (%s)\nAddress: /chat?c=%s&m=%s\n", h.Title, h.At.Format("2 January 2006"), h.Conv, h.Msg)
		path := Path(all, Deepest(all, h.Msg))
		at := slices.IndexFunc(path, func(m Message) bool { return m.ID == h.Msg })
		for i := max(0, at-1); i < min(len(path), at+3); i++ {
			who := "Earl"
			if path[i].Role == "assistant" {
				who = "You"
			}
			fmt.Fprintf(&b, "%s: %s\n", who, clip(path[i].Plain(), 1800))
		}
		b.WriteString("\n")
	}
	if len(seen) == 0 {
		return "No earlier chat matches. Try other words.", nil
	}
	return b.String(), nil
}

// like makes a pattern that finds s anywhere.
func like(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
}

// everyWord is a condition that finds every word of q in expr.
func everyWord(expr, q string) (cond string, args []any) {
	cond = "1"
	for _, w := range strings.Fields(q) {
		cond += ` AND ` + expr + ` LIKE ? ESCAPE '\'`
		args = append(args, like(w))
	}
	return cond, args
}

// FindCanvases finds canvases by title or by what the newest version says.
func (s *Store) FindCanvases(ctx context.Context, q string) ([]Canvas, error) {
	cond, args := everyWord(`(a.title || ' ' || (SELECT content FROM canvas_versions v WHERE v.canvas_id = a.id ORDER BY n DESC LIMIT 1))`, q)
	return list(ctx, s, scanCanvas, `SELECT `+canvasCols+` FROM canvases a WHERE `+cond+` ORDER BY a.updated_at DESC LIMIT 40`, args...)
}

// filesInReach leaves out pictures of a file's pages, and files that are only
// in locked or temporary chats.
const filesInReach = `id NOT IN (SELECT j.value FROM files p, json_each(p.pages) j)
	AND (EXISTS (SELECT 1 FROM project_files WHERE file_id = files.id) OR EXISTS (SELECT 1 FROM skill_files WHERE file_id = files.id)
		OR EXISTS (SELECT 1 FROM messages m JOIN conversations c ON c.id = m.conv_id WHERE c.locked = 0 AND c.temporary = 0 AND instr(m.body, files.id) > 0)
		OR NOT EXISTS (SELECT 1 FROM messages m WHERE instr(m.body, files.id) > 0))`

// FindFiles finds files by name.
func (s *Store) FindFiles(ctx context.Context, q string, limit int) ([]File, error) {
	cond, args := everyWord("name", q)
	return list(ctx, s, scanFile, `SELECT `+fileCols+` FROM files WHERE `+cond+` AND `+filesInReach+` ORDER BY created_at DESC LIMIT ?`, append(args, limit)...)
}

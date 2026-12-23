//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// The owner's own files in documents and pages. The model writes
// chatfile:NAME for one, which is kept as the file's address, so that it
// stays when the name is used again. A page in its sandbox can't load that
// address: there the file itself takes its place.

// mostCarried is how much of the owner's files one page brings along.
const mostCarried = 40 << 20

// named puts the addresses of the chat's files in place of chatfile:NAME.
func (t *toolSet) named(kind, text string) (string, error) {
	if kind == "code" || kind == "sheet" || kind == "diagram" || !strings.Contains(text, fileArg) {
		return text, nil
	}
	var b strings.Builder
	for {
		before, rest, ok := strings.Cut(text, fileArg)
		b.WriteString(before)
		if !ok {
			return b.String(), nil
		}
		var f File
		size := 0
		if h, ok := HouseStyle(); ok && h.Logo != "" && logoArg.MatchString(rest) {
			f, size = File{ID: h.Logo}, len("logo")
		}
		for _, one := range slices.Backward(t.files) { // the longest name that fits, and the newest file of it
			for _, n := range []string{one.Name, url.PathEscape(one.Name)} {
				if len(n) > size && len(n) <= len(rest) && strings.EqualFold(rest[:len(n)], n) {
					f, size = one, len(n)
				}
			}
		}
		if size == 0 {
			there := "; the files are: " + t.fileNames()
			if len(t.files) == 0 {
				there = ", and this chat has no files"
			}
			line, _, _ := strings.Cut(rest, "\n")
			return "", errors.New("there is no file called " + strings.TrimSpace(clip(strings.TrimRight(line, `"')>`), 60)) + there)
		}
		b.WriteString(FilePrefix + f.ID)
		text = rest[size:]
	}
}

var logoArg = regexp.MustCompile(`^logo([^\w.-]|$)`)

var ownFile = regexp.MustCompile(regexp.QuoteMeta(FilePrefix) + `([0-9A-Za-z]{10,40})`)

// Carried is a page with the owner's files inside it.
func (c *Chat) Carried(ctx context.Context, text string) string {
	if c == nil || !strings.Contains(text, FilePrefix) {
		return text
	}
	room, had := mostCarried, map[string]string{}
	return ownFile.ReplaceAllStringFunc(text, func(at string) string {
		id := strings.TrimPrefix(at, FilePrefix)
		v, ok := had[id]
		if !ok {
			v = c.dataURL(ctx, id)
			had[id] = v
		}
		if v == "" || len(v) > room {
			return at
		}
		room -= len(v)
		return v
	})
}

// Carries are the names of the owner's files that go out with a page.
func (c *Chat) Carries(ctx context.Context, text string) (names []string) {
	for _, m := range ownFile.FindAllStringSubmatch(text, -1) {
		if f, err := c.Store.File(ctx, m[1]); err == nil && !slices.Contains(names, f.Name) {
			names = append(names, f.Name)
		}
	}
	return
}

func (c *Chat) dataURL(ctx context.Context, id string) string {
	f, err := c.Store.File(ctx, id)
	if err != nil {
		return ""
	}
	if f.Image && len(f.Pages) > 0 { // one that can be seen through is kept so beside the flat one
		if p, err := c.Store.File(ctx, f.Pages[0]); err == nil && p.Mime == "image/png" {
			f = p
		}
	}
	b, err := os.ReadFile(c.Store.Blob(f))
	if err != nil {
		return ""
	}
	mime, _, _ := strings.Cut(f.Mime, ";")
	if strings.EqualFold(path.Ext(f.Name), ".3mf") && isPart(f.Name, b) {
		if s, err := readSolid(f.Name, b); err == nil {
			mime, b = "model/stl", s.stl()
		}
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

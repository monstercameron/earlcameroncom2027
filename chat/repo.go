//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
)

// A public Git repository is read as the archive its host makes of it, and
// kept as one zip whose text can be searched, and whose files can be read one
// by one.

const (
	repoMost = 200 << 20 // of the host's archive
	repoKeep = 40 << 20  // of what is kept
	repoFile = 2 << 20   // of one file
)

// repoHosts are where an archive is, by host. Tests change it.
var repoHosts = map[string]string{
	"github.com":    "https://github.com/%s/archive/%s.zip",
	"gitlab.com":    "https://gitlab.com/%s/-/archive/%s/archive.zip",
	"codeberg.org":  "https://codeberg.org/%s/archive/%s.zip",
	"bitbucket.org": "https://bitbucket.org/%s/get/%s.zip",
}

type repo struct {
	Host, Name string // github.com, owner/name
	Ref, Dir   string // a branch, tag or commit, and a folder
}

func (r repo) String() string {
	s := "https://" + r.Host + "/" + r.Name
	if r.Ref != "" || r.Dir != "" {
		s += map[string]string{"github.com": "/tree/", "gitlab.com": "/-/tree/", "codeberg.org": "/src/branch/", "bitbucket.org": "/src/"}[r.Host] + cmp.Or(r.Ref, "HEAD")
	}
	if r.Dir != "" {
		s += "/" + r.Dir
	}
	return s
}

var errRepo = errors.New("give the address of a public repository on GitHub, GitLab, Codeberg or Bitbucket, such as https://github.com/owner/name")

// parseRepo reads the address of a repository, or of a folder in one, as a
// browser shows it. A bare owner/name is on GitHub.
func parseRepo(s string) (r repo, err error) {
	s = strings.TrimSpace(s)
	s = strings.Replace(strings.TrimPrefix(s, "git+"), "git@", "https://", 1)
	if rest, ok := strings.CutPrefix(s, "https://"); ok && strings.Contains(strings.SplitN(rest, "/", 2)[0], ":") {
		s = "https://" + strings.Replace(rest, ":", "/", 1) // git@github.com:owner/name
	}
	if !strings.Contains(s, "://") {
		first, _, _ := strings.Cut(s, "/")
		if strings.Contains(first, ".") {
			s = "https://" + s
		} else {
			s = "https://github.com/" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return r, errRepo
	}
	r.Host = strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	if repoHosts[r.Host] == "" {
		return r, errRepo
	}
	p := strings.FieldsFunc(u.Path, func(c rune) bool { return c == '/' })
	n := 2
	if r.Host == "gitlab.com" { // which has groups in groups
		if n = slices.Index(p, "-"); n < 0 {
			n = len(p)
		}
	}
	if len(p) < 2 || n < 2 {
		return r, errRepo
	}
	r.Name = strings.TrimSuffix(strings.Join(p[:min(n, len(p))], "/"), ".git")
	rest := p[min(n, len(p)):]
	if r.Host == "gitlab.com" && len(rest) > 0 {
		rest = rest[1:]
	}
	file := false
	if len(rest) > 0 {
		switch rest[0] {
		case "tree", "blob", "raw", "commit", "commits":
			file = rest[0] == "blob" || rest[0] == "raw"
			rest = rest[1:]
		case "src":
			if rest = rest[1:]; r.Host == "codeberg.org" && len(rest) > 0 { // branch, tag or commit
				rest = rest[1:]
			}
		default: // its issues, say
			rest = nil
		}
	}
	if len(rest) > 0 {
		if r.Ref, r.Dir = rest[0], strings.Join(rest[1:], "/"); r.Ref == "HEAD" {
			r.Ref = ""
		}
	}
	if file && r.Dir != "" {
		if r.Dir = path.Dir(r.Dir); r.Dir == "." {
			r.Dir = ""
		}
	}
	return r, r.check()
}

func (r repo) check() error {
	for _, s := range strings.Split(r.Name+"/"+cmp.Or(r.Ref, "x"), "/") {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "?#%\\ ") {
			return errRepo
		}
	}
	return nil
}

// Repo fetches a repository. It returns a zip of the files worth reading and
// a line on what it is.
func (w *Web) repo(ctx context.Context, r repo) (data []byte, about string, err error) {
	raw, err := w.fetch(ctx, fmt.Sprintf(repoHosts[r.Host], r.Name, url.PathEscape(cmp.Or(r.Ref, "HEAD"))), "", repoMost)
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			return nil, "", errors.New("there is no such public repository, or no such branch: " + r.String())
		}
		return nil, "", fmt.Errorf("the repository can't be read: %w", err)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, "", errors.New("the repository can't be read")
	}
	l, err := unpack("repo.zip", raw)
	if err != nil {
		return nil, "", err
	}
	keep := []inner{}
	for _, f := range l {
		_, p, _ := strings.Cut(f.Path, "/") // the folder the host puts it all in
		if r.Dir != "" {
			var ok bool
			if p, ok = strings.CutPrefix(p, strings.Trim(r.Dir, "/")+"/"); !ok {
				continue
			}
		}
		f.Path = p
		keep = append(keep, f)
	}
	if len(keep) == 0 {
		return nil, "", errors.New("there are no files there")
	}
	// The README first and the deep ones last, for when they don't all fit.
	slices.SortStableFunc(keep, func(a, b inner) int {
		me := func(f inner) int {
			if strings.HasPrefix(strings.ToLower(f.Path), "readme") {
				return -1
			}
			return strings.Count(f.Path, "/")
		}
		return cmp.Or(cmp.Compare(me(a), me(b)), strings.Compare(a.Path, b.Path))
	})
	var files []Blob
	all, left := int64(0), 0
	for _, f := range keep {
		if f.Size > repoFile || all+f.Size > repoKeep {
			left++
			continue
		}
		b, err := f.open()
		if err != nil {
			left++
			continue
		}
		all += int64(len(b))
		files = append(files, Blob{f.Path, b})
	}
	if data, err = writeZip(files); err != nil {
		return nil, "", err
	}
	about = "The Git repository " + r.String()
	if c := z.Comment; len(c) >= 12 && len(c) <= 64 && !strings.ContainsFunc(c, func(r rune) bool { return !strings.ContainsRune("0123456789abcdef", r) }) {
		about += " at commit " + c[:12]
	}
	if about += ", without hidden files"; left > 0 {
		about += fmt.Sprintf(" and without %d that are too big", left)
	}
	return data, about, nil
}

// AddRepo puts a public repository among a project's files, or just keeps it
// for the message that is being written.
func (c *Chat) AddRepo(ctx context.Context, project, addr string) (File, error) {
	r, err := parseRepo(addr)
	if err != nil {
		return File{}, err
	}
	if project != "" {
		if _, err := c.Store.Project(ctx, project); err != nil {
			return File{}, err
		}
	}
	data, about, err := c.Web.repo(ctx, r)
	if err != nil {
		return File{}, err
	}
	name := strings.ReplaceAll(r.Name, "/", "-")
	if r.Dir != "" {
		name += "-" + strings.ReplaceAll(r.Dir, "/", "-")
	}
	f, err := c.attach(ctx, clip(name, 100)+".zip", data, r.String(), about+", as it was on "+c.Store.now().Format("2 January 2006")+".\n")
	if err != nil || project == "" {
		return f, err
	}
	return f, c.Store.ProjectFile(ctx, project, f.ID, true)
}

// Refresh reads a project's file again from where it came: a repository or a
// web page.
func (c *Chat) Refresh(ctx context.Context, project, id string) (File, error) {
	old, err := c.Store.File(ctx, id)
	if err != nil {
		return File{}, err
	}
	if old.Origin == "" || project == "" {
		return File{}, errors.New("that file came from here, so there is nothing newer")
	}
	var f File
	if _, err2 := parseRepo(old.Origin); err2 == nil && strings.HasSuffix(old.Name, ".zip") {
		f, err = c.AddRepo(ctx, project, old.Origin)
	} else {
		f, err = c.SaveLink(ctx, project, old.Origin)
	}
	if err != nil {
		return f, err
	}
	return f, c.Store.ProjectFile(ctx, project, old.ID, false)
}

// ---- One file of an archive ------------------------------------------------------------------

// inArchive reads one file of an archive in reach, or lists a folder of it:
// "repo.zip/cmd/main.go".
func (t *toolSet) inArchive(name string) (string, bool, error) {
	for i := len(t.files) - 1; i >= 0; i-- {
		f := t.files[i]
		rest, ok := strings.CutPrefix(name, f.Name)
		rest = strings.TrimLeft(rest, ":/ ")
		if !ok || rest == "" || strings.HasSuffix(rest, "...") || !strings.Contains(".zip.tgz.gz.tar", strings.ToLower(path.Ext(f.Name))) || path.Ext(f.Name) == "" {
			continue
		}
		data, err := os.ReadFile(t.c.Store.Blob(f))
		if err != nil {
			return "", true, err
		}
		l, err := unpack(f.Name, data)
		if err != nil {
			return "", true, err
		}
		rest = strings.TrimSuffix(rest, "/")
		var in []string
		for _, v := range l {
			if v.Path == rest {
				b, err := v.open()
				if err != nil {
					return "", true, err
				}
				d, err := ReadDoc(v.Path, b)
				return d.Text, true, err
			}
			if strings.HasPrefix(v.Path, rest+"/") {
				in = append(in, v.Path)
			}
		}
		if len(in) == 0 {
			return "", true, errors.New("there is no " + rest + " in " + f.Name)
		}
		return fmt.Sprintf("%d files:\n%s", len(in), strings.Join(in[:min(len(in), 1500)], "\n")), true, nil
	}
	return "", false, nil
}

// innerAt says which file of an archive a place in its text is in.
func innerAt(f File, text []rune, at int) string {
	if path.Ext(f.Name) == ".zip" {
		s := string(text[max(0, at-60_000):min(at+3, len(text))])
		if i := strings.LastIndex(s, "\n--- "); i >= 0 {
			if name, _, ok := strings.Cut(s[i+5:], " ---\n"); ok && !strings.Contains(name, "\n") {
				return f.Name + "/" + name
			}
		}
	}
	return f.Name
}

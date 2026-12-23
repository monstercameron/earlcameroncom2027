//go:build !js || !wasm

package chat

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"io"
	"path"
	"slices"
	"strings"
)

// An attached archive is one file whose text is a list of what is in it and
// then the text of everything that has any. Its pictures come along as well.

const (
	packFile = 20 << 20  // of one file inside
	packAll  = 100 << 20 // of everything that is unpacked
	packDocs = 40        // PDFs and Office files that are read
	packList = 600       // names that are listed
)

// inner is a file in an archive.
type inner struct {
	Path string
	Size int64
	open func() ([]byte, error)
}

func isPacked(name string, data []byte) bool {
	return bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("\x1f\x8b")) || strings.EqualFold(path.Ext(name), ".tar") && len(data) > 262 && string(data[257:262]) == "ustar"
}

// unpack lists the files in a zip, tar or gzip, without what systems leave
// behind.
func unpack(name string, data []byte) ([]inner, error) {
	var out []inner
	add := func(p string, size int64, open func() ([]byte, error)) {
		p = path.Clean("/" + strings.ReplaceAll(p, `\`, "/"))[1:]
		for _, s := range strings.Split(p, "/") {
			if s == "" || s == "__MACOSX" || s == "node_modules" || s[0] == '.' {
				return
			}
		}
		out = append(out, inner{p, size, open})
	}
	if bytes.HasPrefix(data, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, ErrFileKind
		}
		for _, f := range z.File {
			if !f.FileInfo().IsDir() {
				add(f.Name, int64(f.UncompressedSize64), func() ([]byte, error) {
					if f.Flags&1 != 0 {
						return nil, errors.New("it is locked with a password")
					}
					return unzip(f, packFile)
				})
			}
		}
		return out, nil
	}
	r := io.Reader(bytes.NewReader(data))
	if bytes.HasPrefix(data, []byte("\x1f\x8b")) {
		g, err := gzip.NewReader(r)
		if err != nil {
			return nil, ErrFileKind
		}
		r = io.LimitReader(g, packAll)
		low := strings.ToLower(name)
		if !strings.HasSuffix(low, ".tgz") && !strings.HasSuffix(low, ".tar.gz") {
			b, err := io.ReadAll(io.LimitReader(r, packFile))
			if err != nil {
				return nil, ErrFileKind
			}
			add(strings.TrimSuffix(path.Base(name), path.Ext(name)), int64(len(b)), func() ([]byte, error) { return b, nil })
			return out, nil
		}
	}
	t := tar.NewReader(r)
	for {
		h, err := t.Next()
		if err != nil {
			if len(out) == 0 && err != io.EOF {
				return nil, ErrFileKind
			}
			return out, nil
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(t, packFile+1))
		if err == nil && len(b) > packFile {
			err = errors.New("it is too big")
		}
		add(h.Name, h.Size, func() ([]byte, error) { return b, err })
	}
}

func bytesWords(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d kB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

func readPacked(name string, data []byte, deep int) (Doc, error) {
	if deep > mostLetters {
		return Doc{}, ErrFileKind
	}
	l, err := unpack(name, data)
	if err != nil {
		return Doc{}, err
	}
	if len(l) == 0 {
		return Doc{Text: "(There is nothing in this archive.)"}, nil
	}
	slices.SortStableFunc(l, func(a, b inner) int { return strings.Compare(a.Path, b.Path) })
	var list, b strings.Builder
	var pics album
	all, docs, runes := int64(0), 0, 0
	fmt.Fprintf(&list, "%d files:\n", len(l))
	for i, f := range l {
		why := ""
		switch ext := strings.ToLower(path.Ext(f.Path)); {
		case all > packAll || runes > maxDoc:
			why = "not read: the archive is too big"
		case slices.Contains([]string{".zip", ".gz", ".tgz", ".tar"}, ext):
			why = "not opened: an archive in the archive"
		default:
			in, err := f.open()
			all += int64(len(in))
			if err != nil {
				why = "not read"
				break
			}
			if isPicture(f.Path) || ext == ".webp" || ext == ".gif" {
				if why = "a picture"; !pics.add(f.Path+".jpg", in) {
					why = "a picture, not shown"
				}
				break
			}
			if bytes.HasPrefix(in, []byte("%PDF-")) || bytes.HasPrefix(in, []byte("PK")) {
				if docs++; docs > packDocs {
					why = "not read: there are too many documents"
					break
				}
			}
			d, err := readDoc(f.Path, in, deep+1)
			if err != nil {
				why = "not text"
				break
			}
			for _, s := range d.Scans {
				pics.put(f.Path+", "+s.Name, s.Data)
			}
			runes += len(d.Text)
			fmt.Fprintf(&b, "\n--- %s ---\n%s\n", f.Path, strings.TrimSpace(d.Text))
		}
		if i < packList {
			if fmt.Fprintf(&list, "- %s (%s", f.Path, bytesWords(f.Size)); why != "" {
				list.WriteString(", " + why)
			}
			list.WriteString(")\n")
		} else if i == packList {
			fmt.Fprintf(&list, "- and %d more\n", len(l)-packList)
		}
	}
	return Doc{Text: list.String() + b.String(), Note: pics.note("archive"), Scans: pics.l}, nil
}

// album gathers the pictures in a file: the first dozen, each once, without
// the tiny ones.
type album struct {
	l    []Blob
	seen map[uint64]bool
	left int
}

func (a *album) put(name string, jpg []byte) bool {
	if len(a.l) >= maxScans {
		a.left++
		return false
	}
	a.l = append(a.l, Blob{name, jpg})
	return true
}

func (a *album) add(name string, data []byte) bool {
	h := fnv.New64a()
	_, _ = h.Write(data)
	if a.seen == nil {
		a.seen = map[uint64]bool{}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || a.seen[h.Sum64()] || min(cfg.Width, cfg.Height) < 48 || cfg.Width*cfg.Height > 40_000_000 {
		return false
	}
	a.seen[h.Sum64()] = true
	if len(a.l) >= maxScans {
		a.left++
		return false
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b, err := asJPEG(upright(flat(im, picSide), orientation(data)), 82)
	return err == nil && a.put(name, b)
}

func (a *album) note(in string) string {
	if a.left == 0 {
		return ""
	}
	return fmt.Sprintf("There are %d pictures in the %s; the first %d are attached.", len(a.l)+a.left, in, len(a.l))
}

// officePics are the pictures in a Word, PowerPoint, OpenDocument, Excel or
// EPUB file.
func officePics(z *zip.Reader) (a album) {
	n, all := 0, int64(0)
	for _, f := range z.File {
		dir := path.Dir(f.Name)
		if !isPicture(f.Name) && !strings.HasSuffix(f.Name, ".gif") || !strings.HasSuffix(dir, "/media") && dir != "Pictures" && !strings.Contains(strings.ToLower(f.Name), "image") {
			continue
		}
		if all += int64(f.UncompressedSize64); all > packAll {
			break
		}
		if b, err := unzip(f, packFile); err == nil && a.add(fmt.Sprintf("picture %d.jpg", n+1), b) {
			n++
		}
	}
	return a
}

// writeZip packs files together.
func writeZip(files []Blob) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		w, err := z.Create(f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return b.Bytes(), err
}

//go:build !js || !wasm

package pages

import (
	"errors"
	"io"
	"io/fs"
	"time"
)

// Stamp gives every file in fsys the modification time t.
//
// Files in an embed.FS have no modification time, and Wire's
// compresshttp.File derives its ETag from name, size and modification time
// only (GoWebFrameWire#187). Two builds whose files differ but keep their
// size (a fixed-length nonce or asset hash in a page, a one-letter edit)
// would then share an ETag, and a returning visitor would get a 304 for the
// old copy: old asset URLs, an old CSP nonce, a broken page. Stamping the
// build time makes every build's validators new, and Last-Modified true.
func Stamp(fsys fs.FS, t time.Time) fs.FS { return stampFS{fsys, t} }

type stampFS struct {
	fs.FS
	t time.Time
}

func (s stampFS) Open(name string) (fs.File, error) {
	f, err := s.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return stampFile{f, s.t}, nil
}

func (s stampFS) Stat(name string) (fs.FileInfo, error) {
	fi, err := fs.Stat(s.FS, name)
	if err != nil {
		return nil, err
	}
	return stampInfo{fi, s.t}, nil
}

type stampFile struct {
	fs.File
	t time.Time
}

func (f stampFile) Stat() (fs.FileInfo, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return stampInfo{fi, f.t}, nil
}

// Seek and ReadAt pass through so ranges and http.ServeContent still work.
func (f stampFile) Seek(off int64, whence int) (int64, error) {
	if s, ok := f.File.(io.Seeker); ok {
		return s.Seek(off, whence)
	}
	return 0, errors.ErrUnsupported
}

func (f stampFile) ReadAt(p []byte, off int64) (int, error) {
	if r, ok := f.File.(io.ReaderAt); ok {
		return r.ReadAt(p, off)
	}
	return 0, errors.ErrUnsupported
}

func (f stampFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if d, ok := f.File.(fs.ReadDirFile); ok {
		return d.ReadDir(n)
	}
	return nil, errors.ErrUnsupported
}

type stampInfo struct {
	fs.FileInfo
	t time.Time
}

func (i stampInfo) ModTime() time.Time { return i.t }

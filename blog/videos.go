//go:build !js || !wasm

package blog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// Videos are stored as uploaded: there is no transcoding here, so authors
// upload MP4 (H.264 or H.265 with AAC) or WebM, which every current browser
// plays. The file is streamed to disk while it is hashed, never held in
// memory, and named by the hash like pictures.

// MaxVideoBytes caps an upload.
const MaxVideoBytes = 200 << 20

// ErrNotVideo is returned for uploads that aren't MP4 or WebM.
var ErrNotVideo = errors.New("blog: that file isn't an MP4 or WebM video")

// VideoFile is an uploaded video.
type VideoFile struct {
	Name  string // abcdef….mp4
	Bytes int64
}

var videoNameRE = regexp.MustCompile(`^[a-f0-9]{24}\.(mp4|webm)$`)

// ValidVideoName reports whether name looks like an uploaded video's name.
func ValidVideoName(name string) bool { return videoNameRE.MatchString(name) }

// VideoDir is where uploaded videos are kept.
func (s *Store) VideoDir() string { return filepath.Join(s.dir, "videos") }

// SaveVideo stores an upload after checking its first bytes.
func (s *Store) SaveVideo(ctx context.Context, r io.Reader) (VideoFile, error) {
	dir := s.VideoDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return VideoFile{}, err
	}
	head := make([]byte, 16)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return VideoFile{}, ErrNotVideo
	}
	head = head[:n]
	ext := ""
	switch {
	case len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")):
		ext = ".mp4"
	case len(head) >= 4 && bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		ext = ".webm"
	default:
		return VideoFile{}, ErrNotVideo
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return VideoFile{}, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(io.MultiReader(bytes.NewReader(head), r), MaxVideoBytes+1))
	if err != nil {
		return VideoFile{}, err
	}
	if written > MaxVideoBytes {
		return VideoFile{}, fmt.Errorf("blog: the video is larger than %d MB", MaxVideoBytes>>20)
	}
	if err := tmp.Sync(); err != nil {
		return VideoFile{}, err
	}
	if err := tmp.Close(); err != nil {
		return VideoFile{}, err
	}
	name := hex.EncodeToString(h.Sum(nil)[:12]) + ext
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return VideoFile{}, err
	}
	v := VideoFile{Name: name, Bytes: written}
	_, err = s.db.ExecContext(ctx, `INSERT INTO videos (name, bytes, created_at) VALUES (?, ?, ?) ON CONFLICT(name) DO NOTHING`, name, written, s.now().Unix())
	return v, err
}

// Videos lists uploaded videos, newest first.
func (s *Store) Videos(ctx context.Context) ([]VideoFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, bytes FROM videos ORDER BY created_at DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VideoFile
	for rows.Next() {
		var v VideoFile
		if err := rows.Scan(&v.Name, &v.Bytes); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// EmbedDir keeps provider stills (YouTube thumbnails) fetched for embeds.
func (s *Store) EmbedDir() string { return filepath.Join(s.dir, "embeds") }

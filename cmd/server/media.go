package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// video serves an uploaded video. http.ServeContent answers Range requests,
// which players use to seek and to read the length without downloading the
// whole file.
func video(dir fs.FS, name string, w http.ResponseWriter, r *http.Request) {
	if !blog.ValidVideoName(name) {
		http.NotFound(w, r)
		return
	}
	f, err := dir.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	rs, ok := f.(io.ReadSeeker)
	if err != nil || !ok || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if filepath.Ext(name) == ".webm" {
		w.Header().Set("Content-Type", "video/webm")
	} else {
		w.Header().Set("Content-Type", "video/mp4")
	}
	http.ServeContent(w, r, name, fi.ModTime(), rs)
}

const (
	failedPosterTTL  = time.Hour
	maxFailedPosters = 256
)

// posters fetches YouTube thumbnails once and keeps them, so a page with an
// embed asks nothing of YouTube until the reader presses play.
type posters struct {
	dir    string
	allow  func(context.Context, string) (bool, error)
	client *http.Client
	logger *slog.Logger
	mu     sync.Mutex
	failed map[string]time.Time // ids that had no thumbnail, retried after an hour
}

func newPosters(dir string, allow func(context.Context, string) (bool, error), logger *slog.Logger) *posters {
	return &posters{
		dir:    dir,
		allow:  allow,
		logger: logger,
		client: &http.Client{Timeout: 8 * time.Second},
		failed: map[string]time.Time{},
	}
}

func (p *posters) serve(id string, w http.ResponseWriter, r *http.Request) {
	if !blog.ValidYouTubeID(id) {
		http.NotFound(w, r)
		return
	}
	if p.allow != nil {
		ok, err := p.allow(r.Context(), id)
		if err != nil {
			p.logger.ErrorContext(r.Context(), "youtube thumbnail lookup", "id", id, "err", err)
			http.Error(w, "Unavailable", http.StatusServiceUnavailable)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
	}
	path := filepath.Join(p.dir, "youtube-"+id+".jpg")
	if _, err := os.Stat(path); err != nil {
		if err := p.fetch(r.Context(), id, path); err != nil {
			w.Header().Set("Cache-Control", "public, max-age=300")
			http.NotFound(w, r)
			return
		}
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "poster.jpg", fi.ModTime(), f)
}

func (p *posters) fetch(ctx context.Context, id, path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil // another request fetched it while this one waited
	}
	now := time.Now()
	if t, ok := p.failed[id]; ok {
		if now.Sub(t) < failedPosterTTL {
			return errors.New("no thumbnail")
		}
		delete(p.failed, id)
	}
	// maxresdefault is 1280x720 when the uploader's video is HD; hqdefault
	// (480x360, letterboxed) always exists.
	for _, size := range []string{"maxresdefault", "hqdefault"} {
		body, err := p.get(ctx, "https://i.ytimg.com/vi/"+id+"/"+size+".jpg")
		if err != nil {
			continue
		}
		if err := os.MkdirAll(p.dir, 0o755); err != nil {
			return err
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, body, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}
	p.recordFailedLocked(id, now)
	p.logger.Warn("youtube thumbnail unavailable", "id", id)
	return errors.New("no thumbnail")
}

func (p *posters) recordFailedLocked(id string, now time.Time) {
	for k, t := range p.failed {
		if now.Sub(t) >= failedPosterTTL {
			delete(p.failed, k)
		}
	}
	for len(p.failed) >= maxFailedPosters {
		var oldestKey string
		var oldestTime time.Time
		for k, t := range p.failed {
			if oldestKey == "" || t.Before(oldestTime) {
				oldestKey, oldestTime = k, t
			}
		}
		delete(p.failed, oldestKey)
	}
	p.failed[id] = now
}

func (p *posters) get(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/jpeg") {
		return nil, errors.New(resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil || len(body) > 2<<20 || len(body) < 1000 {
		return nil, errors.New("bad thumbnail")
	}
	return body, nil
}

// contentPolicy widens the framework's Content-Security-Policy on blog and
// editor pages, which may embed YouTube or Vimeo players (frame-src), play
// videos from other hosts (media-src) and show pictures from other hosts
// (img-src). The chat plays recordings the owner picks, from memory.
func contentPolicy() []app.HandlerOption {
	media := app.CSPSources{
		Frame: []string{"https://www.youtube-nocookie.com", "https://player.vimeo.com"},
		Media: []string{"'self'", "https:"},
		Img:   []string{"'self'", "https:", "data:"},
	}
	watchCSP := app.CSPSources{
		Script: []string{"'self'", "https://www.youtube.com", "https://s.ytimg.com"},
		Frame:  []string{"https://www.youtube.com", "https://www.youtube-nocookie.com"},
		Media:  []string{"'self'", "blob:", "https:"},
		Img:    []string{"'self'", "https:", "data:", "blob:"},
		Worker: []string{"'self'", "blob:"},
	}
	return []app.HandlerOption{
		app.CSPForPath("/blog", media), app.CSPForPath("/es/blog", media), app.CSPForPath("/admin", media),
		app.CSPForPath("/watch", watchCSP), app.CSPForPath("/es/watch", watchCSP),
		app.CSPForPath("/chat", app.CSPSources{Media: []string{"'self'", "blob:"}}),
	}
}

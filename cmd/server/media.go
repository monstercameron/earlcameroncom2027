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

// posters fetches YouTube thumbnails once and keeps them, so a page with an
// embed asks nothing of YouTube until the reader presses play.
type posters struct {
	dir    string
	client *http.Client
	logger *slog.Logger
	mu     sync.Mutex
	failed map[string]time.Time // ids that had no thumbnail, retried after an hour
}

func newPosters(dir string, logger *slog.Logger) *posters {
	return &posters{dir: dir, logger: logger, client: &http.Client{Timeout: 8 * time.Second}, failed: map[string]time.Time{}}
}

func (p *posters) serve(id string, w http.ResponseWriter, r *http.Request) {
	if !blog.ValidYouTubeID(id) {
		http.NotFound(w, r)
		return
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
	if t, ok := p.failed[id]; ok && time.Since(t) < time.Hour {
		return errors.New("no thumbnail")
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
	p.failed[id] = time.Now()
	p.logger.Warn("youtube thumbnail unavailable", "id", id)
	return errors.New("no thumbnail")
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

// mediaCSP widens the framework's Content-Security-Policy on blog and
// editor pages, which may embed YouTube or Vimeo players (frame-src), play
// videos from other hosts (media-src) and show pictures from other hosts
// (img-src). The framework writes the policy and offers no way to extend it
// (GoWebFrameWerks#207), so the header is amended on its way out.
func mediaCSP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/blog") && !strings.HasPrefix(p, "/es/blog") && !strings.HasPrefix(p, "/admin") {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(&cspWriter{ResponseWriter: w}, r)
	})
}

type cspWriter struct {
	http.ResponseWriter
	done bool
}

func (c *cspWriter) amend() {
	if c.done {
		return
	}
	c.done = true
	h := c.Header()
	if csp := h.Get("Content-Security-Policy"); csp != "" {
		csp = addCSPSources(csp, "frame-src", "https://www.youtube-nocookie.com", "https://player.vimeo.com")
		csp = addCSPSources(csp, "media-src", "'self'", "https:")
		csp = addCSPSources(csp, "img-src", "'self'", "https:", "data:")
		h.Set("Content-Security-Policy", csp)
	}
}

func (c *cspWriter) WriteHeader(code int) { c.amend(); c.ResponseWriter.WriteHeader(code) }

func (c *cspWriter) Write(b []byte) (int, error) { c.amend(); return c.ResponseWriter.Write(b) }

func (c *cspWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *cspWriter) Flush() {
	c.amend()
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// addCSPSources adds sources to a directive, creating it if it's missing.
func addCSPSources(csp, directive string, sources ...string) string {
	dirs := strings.Split(csp, ";")
	for i, d := range dirs {
		f := strings.Fields(d)
		if len(f) > 0 && f[0] == directive {
			for _, s := range sources {
				if !contains(f[1:], s) {
					f = append(f, s)
				}
			}
			dirs[i] = " " + strings.Join(f, " ")
			return strings.TrimSpace(strings.Join(dirs, ";"))
		}
	}
	return strings.TrimRight(csp, "; ") + "; " + directive + " " + strings.Join(sources, " ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

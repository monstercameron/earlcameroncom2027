package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

const siteURL = "https://www.earlcameron.com"

// openBlog opens the blog's database and pictures under dir and connects
// the pages to them. On a first start, with no author yet, it logs the
// one-time link that sets up the editor.
func openBlog(ctx context.Context, dir string, logger *slog.Logger) (*blog.Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("blog data dir: %w", err)
	}
	s, err := blog.Open(dir)
	if err != nil {
		return nil, err
	}
	token, err := ui.UseBlog(ctx, s, logger)
	if err != nil {
		s.Close()
		return nil, err
	}
	logger.Info("blog store open", "dir", dir)
	// The setup link is the only way in until an author exists. It lives in
	// memory, so a restart replaces it. It is logged, and written to a file
	// only the server's user can read, for when the log isn't at hand (fw dev
	// discards it).
	linkFile := filepath.Join(dir, "setup-link.txt")
	if token == "" {
		_ = os.Remove(linkFile)
		return s, nil
	}
	link := "/admin/setup?token=" + token
	logger.Warn("blog editor not set up: open the setup link within the hour", "path", link, "file", linkFile)
	if err := os.WriteFile(linkFile, []byte(link+"\n"), 0o600); err != nil {
		logger.Warn("blog setup link file", "err", err)
	}
	return s, nil
}

// blogFiles serves what the blog has outside the app: the Atom and RSS feeds,
// the uploaded pictures and videos, YouTube stills for embeds, and a sitemap
// that lists the posts. Everything else goes on to next.
func blogFiles(s *blog.Store, public fs.FS, logger *slog.Logger, next http.Handler) http.Handler {
	images := os.DirFS(s.ImageDir())
	videos := os.DirFS(s.VideoDir())
	stills := newPosters(s.EmbedDir(), s.HasYouTubeID, logger)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		switch p := r.URL.Path; {
		case p == "/blog/feed.xml":
			feed(s, logger, w, r)
		case p == "/blog/rss.xml":
			rssFeed(s, logger, w, r)
		case strings.HasPrefix(p, "/blog/img/"):
			picture(images, strings.TrimPrefix(p, "/blog/img/"), w, r)
		case strings.HasPrefix(p, blog.VideoPrefix):
			video(videos, strings.TrimPrefix(p, blog.VideoPrefix), w, r)
		case strings.HasPrefix(p, "/blog/embed/youtube/") && strings.HasSuffix(p, ".jpg"):
			stills.serve(strings.TrimSuffix(strings.TrimPrefix(p, "/blog/embed/youtube/"), ".jpg"), w, r)
		case p == "/sitemap.xml":
			sitemap(s, public, logger, w, r)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func feed(s *blog.Store, logger *slog.Logger, w http.ResponseWriter, r *http.Request) {
	body, updated, err := s.Atom(r.Context(), siteURL, "Earl Cameron", 20)
	if err != nil {
		logger.ErrorContext(r.Context(), "blog feed", "err", err)
		http.Error(w, "The feed isn't available right now.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=900")
	http.ServeContent(w, r, "feed.xml", updated, bytes.NewReader(body))
}

func rssFeed(s *blog.Store, logger *slog.Logger, w http.ResponseWriter, r *http.Request) {
	body, updated, err := s.RSS(r.Context(), siteURL, "Earl Cameron", 20)
	if err != nil {
		logger.ErrorContext(r.Context(), "blog rss feed", "err", err)
		http.Error(w, "The feed isn't available right now.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=900")
	http.ServeContent(w, r, "rss.xml", updated, bytes.NewReader(body))
}

// picture serves an uploaded picture. Names are content hashes, so a name
// never changes what it points to and browsers may keep it for a year. A
// browser that can't show WebP gets the JPEG made alongside it.
func picture(images fs.FS, name string, w http.ResponseWriter, r *http.Request) {
	if !blog.ValidImageFile(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Add("Vary", "Accept")
	if !acceptsWebP(r.Header.Values("Accept")) {
		name = strings.TrimSuffix(name, ".webp") + ".jpg"
	}
	f, err := images.Open(name)
	if errors.Is(err, fs.ErrNotExist) && strings.Contains(name, "-") {
		// Pictures uploaded before smaller copies were made have none:
		// the full size stands in, under the same immutable name.
		name = strings.Replace(name, "-"+strconv.Itoa(blog.DisplayWidth), "", 1)
		f, err = images.Open(name)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if filepath.Ext(name) == ".webp" {
		w.Header().Set("Content-Type", "image/webp")
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, name, fi.ModTime(), rs)
}

// sitemap is the build-time sitemap with the blog, its posts and the public
// canvases added.
func sitemap(s *blog.Store, public fs.FS, logger *slog.Logger, w http.ResponseWriter, r *http.Request) {
	base, err := fs.ReadFile(public, "sitemap.xml")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	posts, _, err := s.Posts(r.Context(), blog.ListQuery{Limit: 5000})
	if err != nil {
		logger.ErrorContext(r.Context(), "blog sitemap", "err", err)
		posts = nil // the pages without the posts beat no sitemap
	}
	var b strings.Builder
	alt := func(en, es string) string {
		return fmt.Sprintf("    <xhtml:link rel=\"alternate\" hreflang=\"en\" href=\"%s\"/>\n    <xhtml:link rel=\"alternate\" hreflang=\"es\" href=\"%s\"/>\n    <xhtml:link rel=\"alternate\" hreflang=\"x-default\" href=\"%s\"/>\n", en, es, en)
	}
	newest := time.Time{}
	for _, p := range posts {
		if p.Updated.After(newest) {
			newest = p.Updated
		}
	}
	for _, path := range []string{"/blog"} {
		for _, loc := range []string{siteURL + path, siteURL + "/es" + path} {
			b.WriteString("  <url>\n    <loc>" + loc + "</loc>\n")
			if !newest.IsZero() {
				b.WriteString("    <lastmod>" + newest.Format("2006-01-02") + "</lastmod>\n")
			}
			b.WriteString(alt(siteURL+path, siteURL+"/es"+path) + "  </url>\n")
		}
	}
	for _, p := range posts {
		path := "/blog/" + p.Slug
		for _, loc := range []string{siteURL + path, siteURL + "/es" + path} {
			b.WriteString("  <url>\n    <loc>" + loc + "</loc>\n    <lastmod>" + p.Updated.Format("2006-01-02") + "</lastmod>\n")
			b.WriteString(alt(siteURL+path, siteURL+"/es"+path) + "  </url>\n")
		}
	}
	canvases, err := ui.PublicCanvases(r.Context())
	if err != nil {
		logger.ErrorContext(r.Context(), "canvas sitemap", "err", err)
	}
	for _, c := range canvases {
		b.WriteString("  <url>\n    <loc>" + siteURL + c.Path + "</loc>\n    <lastmod>" + c.Updated.Format("2006-01-02") + "</lastmod>\n  </url>\n")
	}
	out := bytes.Replace(base, []byte("</urlset>"), []byte(b.String()+"</urlset>"), 1)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(out)
}

// blogSetupLink prints the pending setup link ("server blog-setup-link"),
// for an image with no shell to read the file with.
func blogSetupLink(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, "setup-link.txt"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "No setup link: the editor is already set up, or the server hasn't started since.")
		return 1
	}
	fmt.Print(string(b))
	return 0
}

// blogReset removes the author and every session ("server blog-reset"), for
// a lost password or authenticator. Posts and pictures stay. The next start
// offers setup again.
func blogReset(dir string) int {
	s, err := blog.Open(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "blog-reset:", err)
		return 1
	}
	defer s.Close()
	if err := s.ResetAuthor(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "blog-reset:", err)
		return 1
	}
	fmt.Println("The editor's password, authenticator and sessions are cleared. Restart the server, then use the setup link it logs.")
	return 0
}

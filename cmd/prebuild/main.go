//go:build !js || !wasm

// Command prebuild does the server's expensive work once, at build time, so
// a request only ever picks a file:
//
//  1. It renders every page (English and Spanish, plus the not-found page)
//     through the real Werks handler into prerendered/, with a pages.json of
//     the status and headers each page is served with.
//  2. It writes name.br (brotli, quality 11) and name.gz (gzip, level 9)
//     beside every compressible file in prerendered/, public/ and dist/,
//     keeping a sibling only when it is meaningfully smaller.
//
// Run it after "fw build" and before building the server, which embeds the
// results:
//
//	go run -tags=production ./cmd/prebuild
//
// It fails, failing the image build, if a page doesn't render or nothing
// was compressed.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	assets "github.com/monstercameron/earlcameroncom2027"
	"github.com/monstercameron/earlcameroncom2027/pages"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// routes are the site's pages; notFound renders the 404 page per language.
var (
	routes   = []string{"/", "/encores", "/services", "/es", "/es/encores", "/es/services"}
	notFound = map[string]string{"/": "/__not-found", "/es/": "/es/__not-found"}
)

func main() {
	start := time.Now()
	if err := prerender("prerendered"); err != nil {
		fail(err)
	}
	n, webpBytes, jpgBytes, err := jpegFallbacks("public/img")
	if err != nil {
		fail(err)
	}
	if n == 0 {
		fail(errors.New("no WebP images found for JPEG fallbacks"))
	}
	fmt.Printf("prebuild: %d JPEG fallbacks, WebP %s -> JPEG %s\n", n, kb(webpBytes), kb(jpgBytes))
	var total stats
	for _, dir := range []string{"prerendered", "public", "dist", "dist-private"} {
		s, err := precompressDir(dir)
		if err != nil {
			fail(err)
		}
		fmt.Printf("prebuild: %-12s %3d files compressed, %s -> br %s / gzip %s\n",
			dir, s.files, kb(s.raw), kb(s.br), kb(s.gz))
		total.add(s)
	}
	if total.files == 0 {
		fail(errors.New("nothing was compressed"))
	}
	fmt.Printf("prebuild: done in %s\n", time.Since(start).Round(time.Millisecond))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "prebuild:", err)
	os.Exit(1)
}

// --- prerender -------------------------------------------------------------

var (
	shellTheme  = regexp.MustCompile(`<div[^>]*\sdata-theme="([a-z]+)"`)
	requestIDRE = regexp.MustCompile(`<meta name="fw-request-id" content="[^"]*"\s*/?>`)
)

// skipHeaders are per-request or per-response-encoding and must not be
// frozen into the manifest.
var skipHeaders = map[string]bool{
	"Date": true, "Content-Length": true, "Content-Encoding": true, "Vary": true,
	"Cache-Control": true, "Alt-Svc": true, "X-Fw-Request-Id": true, "Etag": true, "Last-Modified": true,
}

func prerender(out string) error {
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, ".keep"), nil, 0o644); err != nil {
		return err
	}
	// The page's inline <style> is allowed by a CSP nonce, which the client
	// reuses for styles it adds later. A prerendered page needs one fixed
	// value: a fresh random one per build, which no one can predict before
	// the build exists. No inline script runs on these pages (scripts are
	// external with SRI; the inline ones are JSON data), so the nonce is
	// dropped from script-src and only allows styles.
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	buildNonce := base64.RawStdEncoding.EncodeToString(nonce)

	handler := ui.NewPublicApp().Handler(app.WithAssets(assets.Dist()), app.WithCSPNonce(func(*http.Request) string { return buildNonce }))
	m := pages.Manifest{Built: time.Now().UTC().Truncate(time.Second), Pages: map[string]pages.Page{}, NotFound: map[string]pages.Page{}}
	render := func(url, file string, wantStatus int, mode string) (pages.Page, error) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(widgets.WithMode(req.Context(), mode))
		handler.ServeHTTP(rec, req)
		res := rec.Result()
		if res.StatusCode != wantStatus {
			return pages.Page{}, fmt.Errorf("%s: status %d, want %d", url, res.StatusCode, wantStatus)
		}
		if res.Header.Get("Set-Cookie") != "" {
			return pages.Page{}, fmt.Errorf("%s sets a cookie; it can't be prerendered", url)
		}
		body := rec.Body.Bytes()
		header := map[string]string{}
		for k, v := range res.Header {
			if !skipHeaders[k] && len(v) > 0 {
				header[k] = strings.Join(v, ", ")
			}
		}
		if csp := header["Content-Security-Policy"]; csp != "" {
			header["Content-Security-Policy"] = fixCSP(csp, buildNonce)
		}
		body = requestIDRE.ReplaceAll(body, nil)
		if !bytes.Contains(body, []byte(`nonce="`+buildNonce+`"`)) {
			return pages.Page{}, fmt.Errorf("%s: the inline style doesn't carry the build nonce", url)
		}
		if bytes.Contains(body, []byte("req-")) && bytes.Contains(body, []byte("fw-request-id")) {
			return pages.Page{}, fmt.Errorf("%s: a per-request ID is still in the page", url)
		}
		// The 404 page is rendered once for every missing URL, so it must not
		// show the URL it was rendered at (only the boot data may carry it).
		if wantStatus == http.StatusNotFound && bytes.Count(body, []byte(url)) > 1 {
			return pages.Page{}, fmt.Errorf("%s: the not-found page shows the rendered URL", url)
		}
		path := filepath.Join(out, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return pages.Page{}, err
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return pages.Page{}, err
		}
		if m := shellTheme.FindSubmatch(body); mode != "" && (m == nil || string(m[1]) != mode) {
			return pages.Page{}, fmt.Errorf("%s: wanted the %s theme, the page element says %q", url, mode, m)
		}
		fmt.Printf("prebuild: rendered %-14s %-5s -> %s (%s)\n", url, mode, file, kb(int64(len(body))))
		return pages.Page{File: file, Status: wantStatus, Header: header}, nil
	}
	for _, r := range routes {
		file := strings.TrimPrefix(r+"/index.html", "/")
		if r == "/" {
			file = "index.html"
		}
		p, err := variants(render, r, file, http.StatusOK)
		if err != nil {
			return err
		}
		m.Pages[r] = p
	}
	for prefix, url := range notFound {
		p, err := variants(render, url, strings.TrimPrefix(prefix+"404.html", "/"), http.StatusNotFound)
		if err != nil {
			return err
		}
		m.NotFound[prefix] = p
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, pages.ManifestName), b, 0o644)
}

// variants renders a page dark (the default) and light, for visitors who
// chose light (ui.ModeCookie), so neither ever paints the other theme first.
func variants(render func(url, file string, status int, mode string) (pages.Page, error), url, file string, status int) (pages.Page, error) {
	p, err := render(url, file, status, "dark")
	if err != nil {
		return p, err
	}
	light, err := render(url, strings.TrimSuffix(file, ".html")+".light.html", status, "light")
	if err != nil {
		return p, err
	}
	p.Variants = map[string]pages.Page{"light": light}
	return p, nil
}

// fixCSP sets the build nonce in style-src and removes nonces from the
// other directives.
func fixCSP(csp, nonce string) string {
	dirs := strings.Split(csp, ";")
	for i, d := range dirs {
		fields := strings.Fields(d)
		if len(fields) == 0 {
			continue
		}
		kept := fields[:1]
		for _, f := range fields[1:] {
			if strings.HasPrefix(f, "'nonce-") {
				if fields[0] == "style-src" {
					kept = append(kept, "'nonce-"+nonce+"'")
				}
				continue
			}
			kept = append(kept, f)
		}
		dirs[i] = " " + strings.Join(kept, " ")
	}
	return strings.TrimSpace(strings.Join(dirs, ";"))
}

// --- precompress -----------------------------------------------------------

// compressibleExt lists the file types worth compressing. Images other than
// SVG and icons, and WOFF2 fonts, are compressed already.
var compressibleExt = map[string]bool{
	".html": true, ".css": true, ".js": true, ".mjs": true, ".json": true, ".svg": true,
	".txt": true, ".xml": true, ".wasm": true, ".ico": true, ".webmanifest": true, ".map": true,
}

const (
	minSize = 512  // smaller bodies gain nothing worth a second file
	keepIf  = 0.95 // keep a sibling only if it is at most 95% of the original
)

type stats struct{ files, raw, br, gz int64 }

func (s *stats) add(o stats) {
	s.files += o.files
	s.raw += o.raw
	s.br += o.br
	s.gz += o.gz
}

func precompressDir(dir string) (stats, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := filepath.Ext(p)
		if ext == ".br" || ext == ".gz" || ext == ".zst" || d.Name() == pages.ManifestName {
			return nil
		}
		if compressibleExt[strings.ToLower(ext)] {
			names = append(names, p)
		}
		return nil
	})
	if err != nil {
		return stats{}, err
	}
	var (
		mu    sync.Mutex
		s     stats
		first error
		wg    sync.WaitGroup
		sem   = make(chan struct{}, 8)
	)
	for _, name := range names {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			r, err := precompressFile(name)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && first == nil {
				first = fmt.Errorf("%s: %w", name, err)
			}
			s.add(r)
		})
	}
	wg.Wait()
	return s, first
}

// precompressFile writes name.br and name.gz when they pay off, and removes
// stale siblings that don't.
func precompressFile(name string) (stats, error) {
	raw, err := os.ReadFile(name)
	if err != nil {
		return stats{}, err
	}
	fi, err := os.Stat(name)
	if err != nil {
		return stats{}, err
	}
	rawTime := fi.ModTime().Add(-time.Second)
	var s stats
	if len(raw) < minSize {
		_ = os.Remove(name + ".br")
		_ = os.Remove(name + ".gz")
		return s, nil
	}
	var br bytes.Buffer
	bw := brotli.NewWriterOptions(&br, brotli.WriterOptions{Quality: brotli.BestCompression, LGWin: 24})
	if _, err := bw.Write(raw); err != nil {
		return s, err
	}
	if err := bw.Close(); err != nil {
		return s, err
	}
	var gz bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if _, err := gw.Write(raw); err != nil {
		return s, err
	}
	if err := gw.Close(); err != nil {
		return s, err
	}
	wrote := false
	for _, v := range []struct {
		ext  string
		data []byte
		n    *int64
	}{{".br", br.Bytes(), &s.br}, {".gz", gz.Bytes(), &s.gz}} {
		if float64(len(v.data)) > keepIf*float64(len(raw)) {
			_ = os.Remove(name + v.ext)
			continue
		}
		// fw build already writes siblings for the client bundle; keep its
		// version when it is the smaller one.
		if fi, err := os.Stat(name + v.ext); err == nil && fi.ModTime().After(rawTime) && fi.Size() <= int64(len(v.data)) {
			*v.n = fi.Size()
			wrote = true
			continue
		}
		if err := os.WriteFile(name+v.ext, v.data, 0o644); err != nil {
			return s, err
		}
		*v.n = int64(len(v.data))
		wrote = true
	}
	if wrote {
		s.files, s.raw = 1, int64(len(raw))
	}
	return s, nil
}

func kb(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.2f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

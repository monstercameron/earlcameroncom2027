//go:build !js || !wasm

// Command server serves earlcameron.com: the Werks app with its embedded Wasm
// client and public files, behind a GoWebFrameWire server for admission,
// graceful drain, readiness and access logs.
//
// Protocols. With TLS (TLS_CERT_FILE and TLS_KEY_FILE, or TLS_SELF_SIGNED=1)
// it listens on TLS_ADDR over TCP for HTTP/1.1 and HTTP/2 (chosen by ALPN)
// and over UDP for HTTP/3, which every response advertises with Alt-Svc; the
// plain ADDR listener then redirects to HTTPS and keeps the health probes.
// Without TLS (behind a proxy or CDN that terminates it) ADDR serves HTTP/1.1
// and cleartext HTTP/2 (h2c).
//
// Compression. Nothing is rendered or compressed per request: cmd/prebuild
// renders every page at build time and writes brotli and gzip siblings for
// pages, public files and the client bundle; the server picks one by
// Accept-Encoding (pages package, public.go, compress.go).
//
// Resilience. HTTP/3 is never fatal: if its UDP port cannot be bound or the
// QUIC server dies, the site keeps serving HTTP/1.1 and HTTP/2, sends
// "Alt-Svc: clear", and retries with backoff (http3.go). Certificates reload
// when the files change or on SIGHUP, keeping the old one if the new one is
// bad, and warn before expiry (tls.go). SIGTERM drains: readiness goes
// first, open requests finish, stragglers are cut at DRAIN_TIMEOUT, and a
// second signal exits at once. Page renders are capped (MAX_INFLIGHT); past
// the cap a request waits QUEUE_TIMEOUT, then gets a 503 with Retry-After.
// Panics get a logged stack and a plain error page. REUSE_PORT=1 lets a new
// process bind while the old one drains (resilience.go, listen.go).
//
// Logs are JSON on stdout (LOG_LEVEL, LOG_FORMAT=text): one line per request
// with method, path, protocol, status, bytes, coding, duration and request
// ID; successful probes only at debug.
//
// Run "server healthcheck" for a container health probe.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWire/wire"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	assets "github.com/monstercameron/earlcameroncom2027"
	"github.com/monstercameron/earlcameroncom2027/chat"
	"github.com/monstercameron/earlcameroncom2027/pages"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// config is read from the environment once at start.
type config struct {
	addr          string        // plain HTTP: the app without TLS, or redirect + probes with it
	tlsAddr       string        // HTTPS over TCP (h1, h2) and UDP (h3)
	certFile      string        // PEM certificate chain
	keyFile       string        // PEM private key
	selfSigned    bool          // generate a throwaway certificate for hosts
	hosts         []string      // names for the self-signed certificate
	acmeDomains   []string      // get certificates from Let's Encrypt for these names
	acmeEmail     string        // contact for expiry notices (optional)
	acmeCache     string        // writable directory for the ACME account and certificates
	acmeDirectory string        // ACME directory URL; empty is Let's Encrypt production
	acmeCAFile    string        // extra root for a private ACME directory
	http3         bool          // serve and advertise HTTP/3 when TLS is on
	altSvcPort    int           // the public UDP port browsers should use for h3
	drainDelay    time.Duration // keep serving after readiness is withdrawn
	drainTimeout  time.Duration // then force-close whatever is still open
	maxInFlight   int           // pages rendering at once before requests queue
	queueTimeout  time.Duration // how long a request waits for a slot before a 503
	reusePort     bool          // SO_REUSEPORT on the TCP listeners
	healthURL     string        // what "server healthcheck" probes
	dataDir       string        // the blog's database and pictures; a volume in the container
}

func (c config) tls() bool {
	return len(c.acmeDomains) > 0 || c.selfSigned || (c.certFile != "" && c.keyFile != "")
}

func loadConfig() config {
	c := config{
		addr:          env("ADDR", ":8080"),
		tlsAddr:       env("TLS_ADDR", ":8443"),
		certFile:      os.Getenv("TLS_CERT_FILE"),
		keyFile:       os.Getenv("TLS_KEY_FILE"),
		selfSigned:    os.Getenv("TLS_SELF_SIGNED") == "1",
		hosts:         strings.Split(env("TLS_HOSTS", "localhost,127.0.0.1,::1"), ","),
		http3:         env("HTTP3", "1") != "0",
		drainDelay:    duration("DRAIN_DELAY", 5*time.Second),
		drainTimeout:  duration("DRAIN_TIMEOUT", 25*time.Second),
		maxInFlight:   integer("MAX_INFLIGHT", 256),
		queueTimeout:  duration("QUEUE_TIMEOUT", 2*time.Second),
		reusePort:     os.Getenv("REUSE_PORT") == "1",
		acmeEmail:     os.Getenv("ACME_EMAIL"),
		acmeCache:     env("ACME_CACHE", "/acme"),
		acmeDirectory: os.Getenv("ACME_DIRECTORY"),
		acmeCAFile:    os.Getenv("ACME_CA_FILE"),
		dataDir:       env("DATA_DIR", "data"),
	}
	for _, d := range strings.Split(os.Getenv("ACME_DOMAINS"), ",") {
		if d = strings.TrimSpace(d); d != "" {
			c.acmeDomains = append(c.acmeDomains, d)
		}
	}
	_, port, _ := net.SplitHostPort(c.tlsAddr)
	c.altSvcPort, _ = strconv.Atoi(env("ALT_SVC_PORT", port))
	_, plain, _ := net.SplitHostPort(c.addr)
	c.healthURL = env("HEALTH_URL", "http://127.0.0.1:"+plain+"/readyz")
	return c
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck(loadConfig().healthURL))
		case "blog-setup-link":
			os.Exit(blogSetupLink(loadConfig().dataDir))
		case "blog-reset":
			os.Exit(blogReset(loadConfig().dataDir))
		}
	}
	logger := newLogger()
	slog.SetDefault(logger)
	if err := run(loadConfig(), logger); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

// listener is one server and the socket it serves.
type listener struct {
	name string
	srv  *http.Server
	ln   net.Listener
	tls  bool
}

func run(c config, logger *slog.Logger) error {
	started := time.Now()
	setMemoryLimit(logger)
	logger.Info("starting",
		"addr", c.addr, "tls_addr", c.tlsAddr, "tls", c.tls(), "self_signed", c.selfSigned,
		"cert_file", c.certFile, "acme_domains", c.acmeDomains, "http3", c.tls() && c.http3, "alt_svc_port", c.altSvcPort,
		"drain_delay", c.drainDelay.String(), "drain_timeout", c.drainTimeout.String(),
		"max_inflight", c.maxInFlight, "queue_timeout", c.queueTimeout.String(),
		"reuse_port", c.reusePort, "go", runtime.Version(), "gomaxprocs", runtime.GOMAXPROCS(0))

	ws, err := wire.New(wire.WithLogger(slog.New(quietWire{logger.Handler()})), wire.WithDrainDelay(c.drainDelay))
	if err != nil {
		return err
	}
	posts, err := openBlog(context.Background(), c.dataDir, logger)
	if err != nil {
		return fmt.Errorf("blog: %w", err)
	}
	defer posts.Close()
	chatCtx, stopChat := context.WithCancel(context.Background())
	defer stopChat()
	chatSvc, closeChat, err := openChat(chatCtx, c.dataDir, logger)
	if err != nil {
		return fmt.Errorf("chat: %w", err)
	}
	defer closeChat()
	jobStore, err := openJobs(context.Background(), c.dataDir, chatSvc, logger)
	if err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	defer jobStore.Close()
	var watchGlimmer *chat.Glimmer
	if chatSvc != nil {
		watchGlimmer = chatSvc.Model
	}
	watchStore, err := openWatch(chatCtx, c.dataDir, watchGlimmer, logger)
	if err != nil {
		return fmt.Errorf("watch: %w", err)
	}
	defer watchStore.Close()
	opts := []app.HandlerOption{
		app.WithAssets(assets.Dist()),
		app.WithHealthChecks("/healthz", "/readyz"),
		// Not ready while the database can't answer: the pages would load
		// but the blog and the editor would fail.
		app.WithReadinessChecks(
			app.ReadinessCheck{Name: "blog", Required: true, Check: posts.Ping},
			app.ReadinessCheck{Name: "jobs", Required: true, Check: jobStore.Ping},
			app.ReadinessCheck{Name: "watch", Required: true, Check: watchStore.Ping},
		),
	}
	opts = append(append(opts, ws.HealthOptions()...), contentPolicy()...)

	// Inside out: the Werks app (live pages, hashed assets, probes) behind a
	// cap on concurrent renders; in front of it the pages prerendered at build
	// time and the public files, both served from precompressed files; cache
	// headers over all; a styled 500 if anything panics.
	// JobsMCPMiddleware runs outside AdminSession so Bearer jobs:mcp clients do not redirect to /admin/login.
	live := newShedder(c.maxInFlight, c.queueTimeout, logger).Wrap(requestMode(ui.JobsMCPMiddleware(ui.AdminSession(ui.WatchFiles(ui.JobsHTTPMiddleware(ui.ChatFiles(apps(opts))))))))
	pre := assets.Prerendered()
	manifest, prerendered, err := pages.Load(pre)
	if err != nil {
		return fmt.Errorf("prerendered pages: %w", err)
	}
	// Only a production build serves them: under fw dev the folder holds
	// whatever the last build left, so edits would show stale and new pages
	// would be 404s.
	prerendered = prerendered && !ds.Dev
	public := assets.Public()
	pages.ModeCookie = ui.ModeCookie
	if prerendered {
		live = manifest.Handler(pre, isLivePath, live)
		logger.Info("serving prerendered pages", "pages", len(manifest.Pages), "not_found_pages", len(manifest.NotFound), "built", manifest.Built)
	} else {
		logger.Warn("rendering live: a development build, or no prerendered pages (run cmd/prebuild)")
	}
	ui.LibFiles = public
	handler := recoverPage(logger, ui.OwnerHint(langParam(cacheControl(blogFiles(posts, public, logger, publicFiles(public, live))))))
	// Each listener's stack is wrapped by Wire once, so admission, drain
	// tracking and the access log see every request exactly once.
	wrap := func(h http.Handler) http.Handler { return ws.Wrap(accessLog(logger, h)) }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		listeners []listener
		h3        *h3Service
		certs     *certStore
	)
	if c.tls() {
		var tc *tls.Config
		challenge := func(h http.Handler) http.Handler { return h }
		if len(c.acmeDomains) > 0 {
			if tc, challenge, err = acmeConfig(ctx, c, logger); err != nil {
				return err
			}
		} else {
			if tc, certs, err = tlsConfig(c, logger); err != nil {
				return err
			}
			go certs.Watch(ctx, time.Minute)
		}
		site := handler
		if c.http3 {
			h3 = newH3Service(c.tlsAddr, tc, nil, logger)
			site = altSvc(h3, c.altSvcPort, 24*time.Hour, handler)
			h3.handler = wrap(site)
		}
		// HTTP/1.1 and HTTP/2 over TLS on TCP; ALPN picks.
		https := app.NewServer(c.tlsAddr, wrap(site), app.WithHTTP2(app.HTTP2Options{MaxConcurrentStreams: 250}))
		https.TLSConfig = tc.Clone()
		listeners = append(listeners, listener{name: "https", srv: https, tls: true})
		// Plain HTTP only redirects, but still answers the probes so a
		// container health check needs no certificate.
		// With ACME it also answers HTTP-01 challenges.
		plain := app.NewServer(c.addr, wrap(challenge(redirectToHTTPS(c.altSvcPort, probesOnly(handler)))))
		listeners = append(listeners, listener{name: "http", srv: plain})
	} else {
		// Behind a TLS-terminating proxy: HTTP/1.1 and cleartext HTTP/2.
		plain := app.NewServer(c.addr, wrap(handler), app.WithHTTP2(app.HTTP2Options{EnableH2C: true, MaxConcurrentStreams: 250}))
		listeners = append(listeners, listener{name: "http", srv: plain})
	}

	// Bind every TCP socket before serving any, so a port clash fails the
	// start cleanly (exit 1, and the orchestrator restarts with backoff).
	for i := range listeners {
		l := &listeners[i]
		l.srv.ErrorLog = slog.NewLogLogger(logger.With("listener", l.name).Handler(), slog.LevelWarn)
		if l.ln, err = listenTCP(ctx, l.srv.Addr, c.reusePort); err != nil {
			return fmt.Errorf("%s: %w", l.name, err)
		}
	}
	errs := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() {
			var err error
			if l.tls {
				err = l.srv.ServeTLS(l.ln, "", "")
			} else {
				err = l.srv.Serve(l.ln)
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- fmt.Errorf("%s: %w", l.name, err)
			}
		}()
		logger.Info("listening", "listener", l.name, "addr", l.ln.Addr().String())
	}
	if h3 != nil {
		go h3.Run(ctx)
	}
	defer watchBoards(ctx, jobStore)()
	logger.Info("ready", "startup_ms", time.Since(started).Milliseconds())

	// SIGTERM or SIGINT drains; a second one exits at once. SIGHUP reloads
	// the TLS certificate.
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	for {
		select {
		case err := <-errs:
			logger.Error("listener failed, shutting down", "err", err)
			_ = shutdown(ws, listeners, h3, c, logger)
			return err
		case sig := <-sigs:
			if sig == syscall.SIGHUP {
				if certs != nil {
					_ = certs.Reload("SIGHUP")
				} else {
					logger.Info("SIGHUP ignored: no TLS certificate to reload")
				}
				continue
			}
			logger.Info("signal received, shutting down", "signal", sig.String())
			go func() {
				for s := range sigs {
					if s != syscall.SIGHUP {
						logger.Warn("second signal, exiting without draining", "signal", s.String())
						os.Exit(1)
					}
				}
			}()
			cancel()
			return shutdown(ws, listeners, h3, c, logger)
		}
	}
}

// shutdown drains in order, logging each phase: readiness is withdrawn first
// and the listeners keep serving for the drain delay so load balancers stop
// sending traffic; then they stop accepting and finish open requests; at
// the drain deadline whatever is left is closed; then Wire cancels any
// request still running.
func shutdown(ws *wire.Server, listeners []listener, h3 *h3Service, c config, logger *slog.Logger) error {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), c.drainTimeout)
	defer cancel()

	logger.Info("shutdown: readiness withdrawn", "drain_delay", c.drainDelay.String())
	if err := ws.BeginDrain(ctx); err != nil {
		logger.Warn("shutdown: drain", "err", err)
	}

	phase := time.Now()
	var wg sync.WaitGroup
	for _, l := range listeners {
		wg.Go(func() {
			if err := l.srv.Shutdown(ctx); err != nil {
				logger.Warn("shutdown: closing open connections", "listener", l.name, "err", err)
				_ = l.srv.Close()
			}
		})
	}
	if h3 != nil {
		wg.Go(func() {
			if err := h3.Shutdown(ctx); err != nil {
				logger.Warn("shutdown: closing open connections", "listener", "http3", "err", err)
				_ = h3.Close()
			}
		})
	}
	wg.Wait()
	logger.Info("shutdown: listeners closed", "ms", time.Since(phase).Milliseconds(), "deadline_hit", ctx.Err() != nil)

	fctx, fcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer fcancel()
	err := ws.Shutdown(fctx)
	logger.Info("shutdown complete", "ms", time.Since(start).Milliseconds(), "err", err)
	return err
}

// isLivePath is what the Werks handler answers itself even when pages are
// prerendered: health probes and the framework's /_fw/ space.
func isLivePath(p string) bool {
	switch {
	case p == "/healthz", p == "/readyz", strings.HasPrefix(p, "/_fw/"):
		return true
	}
	// The blog, workspace, and Screening Room are served live on every request.
	for _, prefix := range []string{"/blog", "/es/blog", "/hub", "/admin", "/chat", "/jobs", "/watch", "/es/watch", "/share", "/canvas"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

// redirectToHTTPS sends plain-HTTP visitors to the HTTPS origin, keeping the
// probes on plain HTTP for the container runtime.
func redirectToHTTPS(port int, probes http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			probes.ServeHTTP(w, r)
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if port != 443 {
			host = net.JoinHostPort(host, strconv.Itoa(port))
		}
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}

// probesOnly limits a handler to the health endpoints.
func probesOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && r.URL.Path != "/readyz" {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// healthcheck probes url and returns a process exit code, for container
// HEALTHCHECK in an image with no shell or curl.
func healthcheck(url string) int {
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, url, resp.Status)
		return 1
	}
	return 0
}

// requestMode renders a live page in the colour mode the visitor chose, as
// the prerendered pages do (ui.ModeCookie).
func requestMode(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Cookie")
		m := pages.RequestMode(r)
		if m == "" {
			m = "dark"
		}
		next.ServeHTTP(w, r.WithContext(widgets.WithMode(r.Context(), m)))
	})
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func integer(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return def
}

func duration(k string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(k)); err == nil && d >= 0 {
		return d
	}
	return def
}

// langParam makes ?lang=es an alias for the language's own address,
// /es/..., in front of everything, prerendered pages included.
func langParam(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to, ok := langRedirect(r); ok {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// langRedirect maps ?lang=xx to the page's address in that language,
// keeping the other parameters: /encores?lang=es&mode=light goes to
// /es/encores?mode=light.
func langRedirect(r *http.Request) (string, bool) {
	q := r.URL.Query()
	lang := q.Get("lang")
	if lang == "" || (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/_fw/") {
		return "", false
	}
	// Escaped, as it goes back out: a decoded backslash or tab would mean
	// something else to the browser.
	p := r.URL.EscapedPath()
	if p == "/es" || strings.HasPrefix(p, "/es/") {
		p = strings.TrimPrefix(p, "/es")
		if p == "" {
			p = "/"
		}
	}
	// What is left may begin with two slashes, which would name another site.
	p = "/" + strings.TrimLeft(p, "/")
	switch lang {
	case "es":
		if p == "/" {
			p = "/es"
		} else {
			p = "/es" + p
		}
	case "en":
	default:
		return "", false
	}
	q.Del("lang")
	if enc := q.Encode(); enc != "" {
		p += "?" + enc
	}
	return p, true
}

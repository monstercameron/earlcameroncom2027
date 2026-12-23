# Quality bar

What "done" means here, and what each check enforces. `tools/qa/run.sh` runs the browser checks against the production container.

A change is done when the fast check passes, the container is rebuilt, `tools/qa/run.sh` passes, and you have looked at the result (screenshots in `tools/qa/out/`). Each area below says what the check enforces and what you must keep true when you write code.

## Responsive

- **Widths:** 1440, 1024, 768, 390 and 320 px. No horizontal scroll and no element past the viewport at any of them (`audit.mjs` reports `HSCROLL`/`OVERFLOW`). It also checks 900 px, where the menu is tightest, and fails with `HEADER` if a menu item touches the name: a new or longer menu label usually needs a look at `navTight` in `style.go`.
- **Spanish runs longer than English.** Check `/es` at 320 px every time. A fixed `1fr 1fr` grid or an unbreakable word can overflow in Spanish only; this has happened before.
- **Grids:** use `repeat(auto-fit, minmax(min(100%, Xrem), 1fr))`, or `minmax(0, 1fr)`, never a bare `1fr` that can't shrink below its content. Long strings such as the email address need `overflow-wrap: anywhere`.
- **Wide and narrow:** use the `wideOnly` / `narrowOnly` sheets to switch content. Hidden copies must be lazy so they never download.

## Accessibility (WCAG 2.2 AA)

- **axe:** zero violations (`wcag2a/aa`, `wcag21a/aa`, `wcag22aa`, `best-practice`) on every page, at 1440, 390 and 320, in both themes. One `h1` per page, no duplicate ids, landmarks present (header, nav, main, footer).
- **Targets:** touch targets are at least 24×24 px (`SMALL` in the audit).
- **Motion:** respect `prefers-reduced-motion`. The audit runs with it set to reduce.
- **Contrast:** must hold in **both** themes. Light is reached by the `ec-mode=light` cookie, not by the system setting.

## Screen readers and accessible names

- **Translated names:** every interactive element has an accessible name, in the page's language. `audit.mjs` lists them all in `out/report.json`. On `/es`, the only names that may match the English page are proper nouns (project names, Earl Cameron, GitHub, LinkedIn, the email address).
- **Name starts with the visible text (WCAG 2.5.3):** prefer a name made only of the on-screen words. Put extra spoken detail in `aria-describedby`, pointing at a visually hidden, `aria-hidden` span; see the score rows in `score.go`.
- **Don't build names from several visually hidden spans with punctuation.** Browsers put a space before each hidden part ("CashFlux , 4,149 commits").
- **Don't add `aria-label`s that merely repeat visible text plus extras.** axe can't compute the visible text of grid rows correctly and flags them.
- **One tab stop per destination:** when a picture links to the same place as a text link beside it, give the picture link `skipTab` (`tabindex="-1"`). It stays clickable and is still read by screen readers.
- **Decorative glyphs** are `Decorative: true`. Informative images have real `alt` text in both languages.

## Keyboard

- Tab order follows reading order, starting with a working skip link. Every stop shows a visible focus ring (`keyboard.mjs` fails on `NO-RING`).
- Menus and popovers open with Enter or Space, close with Escape from anywhere inside them **including the trigger button**, and return focus to the trigger.

## i18n (en, es)

- Every user-visible string, including aria labels, alt text, titles and meta, goes through `messages.go`, with an entry in **both** languages. The URL alone sets the language: `/` and `/es`, `/encores` and `/es/encores`. Accept-Language and a locale cookie are off on purpose (`i18n.Config` in `app.go`).
- `<html lang>` matches the page, the language switch links to the same page in the other language, and hreflang alternates are present.
- Spanish copy avoids gendered self-reference. Numbers and dates use the locale's format (`num()`, `dayMonth()`).
- New page or route: add it to `routes` in `cmd/prebuild/main.go` (and the sitemap) so it is prerendered.

## Theme and colour mode

- **Dark is the default.** The site follows only an explicit choice, not the system setting, so server and client always agree.
- **No flash, ever.** `theme-flash.mjs` traces every frame from first paint until the client is ready and fails if the theme or background changes, with the system in light or dark and after choosing light.
- **Light without a flash:** choosing light sets the `ec-mode=light` cookie. `cmd/prebuild` renders every page in both themes, and `pages` serves the light variant to that cookie with `Vary: Cookie`.
- **The server's mode is seeded** with `widgets.WithMode` (`requestMode` in `cmd/server`, and `cmd/prebuild`); the toggle then renders it, and `Set` on it does nothing. See `newMode` in `ui/mode.go`.
- **Canvas:** `:root` carries the theme background and `color-scheme` (`rootDark`/`rootLight`). Nothing may show the browser's white.
- **Background transitions** on the shell are for toggling only. They must never run on load.

## Images

- **Lazy by default:** every `<img>` uses `lazy()` (`loading=lazy` and `decoding=async`) unless it is part of the largest paint. Then it is eager, and the first one also gets `fetchpriority=high` (`firstRow()` on `/encores`).
- **Check the largest-paint element** in Lighthouse (`lcp-lazy-loaded` must pass). Same-size thumbnails in one row can each be the largest paint.
- **Required attributes:** always set `width`/`height`, plus `srcset`/`sizes` through `sized()` where a `-phone` cut exists.
- **Measure downloads:** `images.mjs` shows what downloads before scrolling. Hidden images must not download.
- **Formats:** WebP is the master, already compressed (re-encoding saves only 6–20% and costs a generation of loss). New pictures go in as WebP: 1200px plus a 720px `-phone` cut. The JPEG fallback is generated by the build and never committed (`.gitignore`). Check with `curl -H 'Accept: image/png,*/*'` that you get `image/jpeg`.
- **Visual sweep:** `node tools/qa/shots.mjs <base>` scrolls every page (both themes, 1440 and 390) and fails on broken images, responses ≥400, console errors or overflow. It writes viewport tiles to `out/shots/` to look at.

## Performance

- **Lighthouse targets:** performance ≥ 90 (mobile with devtools throttling, and desktop), accessibility, best practices and SEO = 100. Current scores: mobile 98–100, desktop 93–95.
- **No per-request rendering or compression of the prerendered pages.** (Live public pages, such as the blog, are gzipped by Werks; the private ones are not, `cmd/server/apps.go` says why.) `cmd/prebuild` renders every page and writes brotli (q11) and gzip (-9) siblings for pages, `public/` and `dist/`; the server only picks a file. Live SSR is a fallback (probes, `/_fw/`, unknown routes in a dev build).
- **First paint:** fonts for the first screen are preloaded. The largest paint is the headline text; keep it from waiting on the Wasm client.

## Server, resilience and logs

- **Protocols:** HTTP/1.1, HTTP/2 and HTTP/3. HTTP/3 is never fatal: it retries with backoff and sends `Alt-Svc: clear` while it is down.
- **Certificates:** three modes, chosen by environment (precedence in this order).
  - `ACME_DOMAINS`: Let's Encrypt via `cmd/server/acme.go`, with the account and certificates in the `/acme` volume. Both challenge types (TLS-ALPN on 443, HTTP-01 on 80) are served, and every name is requested at start so failures show in the log.
  - `TLS_CERT_FILE`/`TLS_KEY_FILE`: reload when the files change or on SIGHUP, and keep the old certificate on failure.
  - `TLS_SELF_SIGNED=1`: local testing only.
- **ACME testing:** test ACME changes against Pebble, never Let's Encrypt (its rate limits are real). Run `podman run -d --name pebble -p 14000:14000 -e PEBBLE_VA_ALWAYS_VALID=1 ghcr.io/letsencrypt/pebble`, then set `ACME_DIRECTORY=https://localhost:14000/dir` and `ACME_CA_FILE` to the copy of `/test/certs/pebble.minica.pem` taken from that container.
- **Shutdown:** SIGTERM withdraws readiness, drains for `DRAIN_DELAY`, then `DRAIN_TIMEOUT` cuts what remains; a second signal exits at once.
- **Load and crashes:** renders are capped (`MAX_INFLIGHT`, then 503 with Retry-After), and panics get a logged stack and a styled error page.
- **Validators:** Wire hashes a file's content for its ETag, once per `compresshttp.File` handler. Make each handler once and keep it (`publicFiles`, `pages`), or every request hashes the file again.
- **Logs:** JSON on stdout, one `request` line per request (method, path, proto, status, bytes, encoding, duration, request_id). Healthy probes log only at debug.
- **Container:** distroless, nonroot (uid 65532), read-only, all capabilities dropped. See `Dockerfile`, `docker-compose.yml` and `.env.example`.
  - The build stage runs on the build platform and cross-compiles only the server, so `linux/amd64,linux/arm64` builds need no emulation.
  - `.github/workflows/image.yml` tests, then pushes to GHCR from `main` and `v*` tags.
  - Never `pkill -x server` on the host: it also kills the container's `/server`. Kill by PID.
- **Tests:** server changes need Go tests in `cmd/server` or `pages`, and a run against the container (curl `--http1.1`, `--http2`, `--http3-only`, with and without `Accept-Encoding`).

## Security headers

- The CSP comes from Werks. Prerendered pages carry a per-build nonce for styles only; no inline script runs, so `script-src` has no nonce.
- The blog and editor routes widen the CSP for embeds (`contentPolicy` in `cmd/server/media.go`): frame-src is the YouTube nocookie and Vimeo players only. No inline `style=` attributes either, even in audited HTML: style-src is nonce-only.
- Never add inline scripts or event-handler attributes. `best-practices` = 100 and the CSP must report no violations (`theme-flash.mjs` and `pre`-style checks watch `securitypolicyviolation`).

## Known false alarms

- An axe run against `fw dev` can crash mid-hot-reload with `null.documentElement`. That isn't a bug; audit the container instead.
- **Test state leaks between runs.** Clear cookies **and** local storage between theme passes (`audit.mjs` does), or a stored choice from the previous pass changes the next page's theme.
- **Synthetic Enter:** CDP key events need `text: "\r"` for Enter to activate a button.

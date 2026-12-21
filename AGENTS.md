# AGENTS.md: earlcameron.com 2027

Instructions for coding agents (Claude Code, Codex, others) working in this repo. Read this file before changing anything. It is the quality bar: work isn't finished until the checks under **Definition of done** pass.

## What this is

Earl Cameron's personal site. It is a showcase of shipping software by directing coding agents, and it is built with Earl's own Go/Wasm stack:

- **GoWebFrameWerks** (Werks) v1.18.0: the framework (`app`, `h`, `css`, `rx`, `router`, `i18n`, `head`).
- **GoWebFrameWidgets** (Widgets) v0.15.3: components and design tokens (`kit`, `widgets`, `ds`, `charts`).
- **GoWebFrameWire** (Wire) v0.3.0: the server layer (admission, drain, health, `compresshttp`).

The audience is recruiters (a 30-second skim on a phone), hiring managers and engineers.

## Toolchain

- Go 1.28rc1 through mise. Prefix every Go command with:
  `eval "$(mise env -s bash)"; export GOTOOLCHAIN=local GOFLAGS=-mod=mod`
- Node 22 through mise (`mise exec node@22 -- …`) for the browser checks. They also need `google-chrome-stable`.
- Containers use rootless **podman**, because the docker socket isn't available. Use `podman build --format docker …`; the OCI format drops HEALTHCHECK.
- The dev host is **arm64**.
- Shell gotcha: `cd dir && cmd &` runs the `cd` in a background subshell, so later commands don't run in `dir`. Use absolute paths.

## Layout

| Path | What |
|---|---|
| `ui/` | The app: routes (`app.go`), pages (`home.go`, `encores.go`, `notfound.go`), the score chart (`score.go`), styles (`style.go`), theme tokens (`theme.go`), copy in both languages (`messages.go`), colour mode (`mode*.go`), images (`images.go`) |
| `glyph/` | 47 SVG glyphs with animations (headed for Widgets as `widgets/glyph`) |
| `ui/blog*.go`, `ui/admin.go` | The blog (`blog.go`, styles in `blog_style.go`), the editor (`admin.go`), the RPC API both share (`blogapi.go`) and its server handlers plus the session middleware (`blog_server.go`, server-only) |
| `blog/` | Server-only blog backend: SQLite store, argon2id + TOTP sign-in, sessions, Markdown, picture processing, Atom feed. `validate.go` is the only file without a build tag; keep the Wasm client from importing the package (it pulls `regexp` and Unicode tables) |
| `content/` | The Encores favourites (data) |
| `cmd/client` | Wasm entry |
| `cmd/prebuild` | Build step: prerenders every page (both languages, both themes, and the 404s) and writes `.br`/`.gz` siblings |
| `pages/` | Serves the prerendered pages: variant by `?mode=` or cookie (`RequestMode`), ETag/304, `Stamp` |
| `cmd/server` | The production server: h1/h2/h3, TLS, compression negotiation, resilience, logs |
| `public/` | Fonts, images, icons, robots, sitemap |
| `tools/qa/` | Browser checks: `run.sh` runs all of them |
| `.work/` | Scratch; git-ignored. Don't rely on anything in it |

## Commands

```bash
# Fast check (run after every change)
go vet ./... && GOOS=js GOARCH=wasm go vet ./ui ./cmd/client \
  && GOOS=js GOARCH=wasm go build -o /dev/null ./cmd/client \
  && go test ./ui ./glyph ./pages ./cmd/...

# Dev server with hot reload on 127.0.0.1:3000
# (it overwrites dist/ with a dev build: GoWebFrameWerks#174)
fw dev

# Production pipeline (the Dockerfile does exactly this)
fw build --profile release && go run -tags=production ./cmd/prebuild \
  && go build -tags=production -o server ./cmd/server

# Container, the test target for every browser check
podman build --format docker -t earlcameron:latest .
podman rm -f ec; podman run -d --name ec --read-only --cap-drop ALL \
  --security-opt no-new-privileges --memory 512m \
  -p 18080:8080 -p 18443:8443/tcp -p 18443:8443/udp \
  -e TLS_SELF_SIGNED=1 -e TLS_HOSTS=localhost,127.0.0.1 -e ALT_SVC_PORT=18443 \
  localhost/earlcameron:latest

# All browser checks against the container (exit 1 on any failure)
mise exec node@22 -- tools/qa/run.sh https://127.0.0.1:18443
```

Always check the **production container**, not `fw dev`. Dev builds carry dev-only warnings, aren't prerendered, and hot reload can break a page mid-check.

## Definition of done

A change is done when the fast check passes, the container is rebuilt, `tools/qa/run.sh` passes, and you have looked at the result (screenshots in `tools/qa/out/`). Each area below says what the check enforces and what you must keep true when you write code.

### Responsive

- **Widths:** 1440, 1024, 768, 390 and 320 px. No horizontal scroll and no element past the viewport at any of them (`audit.mjs` reports `HSCROLL`/`OVERFLOW`).
- **Spanish runs longer than English.** Check `/es` at 320 px every time. A fixed `1fr 1fr` grid or an unbreakable word can overflow in Spanish only; this has happened before.
- **Grids:** use `repeat(auto-fit, minmax(min(100%, Xrem), 1fr))`, or `minmax(0, 1fr)`, never a bare `1fr` that can't shrink below its content. Long strings such as the email address need `overflow-wrap: anywhere`.
- **Wide and narrow:** use the `wideOnly` / `narrowOnly` sheets to switch content. Hidden copies must be lazy so they never download.

### Accessibility (WCAG 2.2 AA)

- **axe:** zero violations (`wcag2a/aa`, `wcag21a/aa`, `wcag22aa`, `best-practice`) on every page, at 1440, 390 and 320, in both themes. One `h1` per page, no duplicate ids, landmarks present (header, nav, main, footer).
- **Targets:** touch targets are at least 24×24 px (`SMALL` in the audit).
- **Motion:** respect `prefers-reduced-motion`. The audit runs with it set to reduce.
- **Contrast:** must hold in **both** themes. Light is reached by the `ec-mode=light` cookie, not by the system setting.

### Screen readers and accessible names

- **Translated names:** every interactive element has an accessible name, in the page's language. `audit.mjs` lists them all in `out/report.json`. On `/es`, the only names that may match the English page are proper nouns (project names, Earl Cameron, GitHub, LinkedIn, the email address).
- **Name starts with the visible text (WCAG 2.5.3):** prefer a name made only of the on-screen words. Put extra spoken detail in `aria-describedby`, pointing at a visually hidden, `aria-hidden` span; see the score rows in `score.go`.
- **Don't build names from several visually hidden spans with punctuation.** Browsers put a space before each hidden part ("CashFlux , 4,149 commits").
- **Don't add `aria-label`s that merely repeat visible text plus extras.** axe can't compute the visible text of grid rows correctly and flags them.
- **One tab stop per destination:** when a picture links to the same place as a text link beside it, give the picture link `skipTab` (`tabindex="-1"`). It stays clickable and is still read by screen readers.
- **Decorative glyphs** are `Decorative: true`. Informative images have real `alt` text in both languages.

### Keyboard

- Tab order follows reading order, starting with a working skip link. Every stop shows a visible focus ring (`keyboard.mjs` fails on `NO-RING`).
- Menus and popovers open with Enter or Space, close with Escape from anywhere inside them **including the trigger button**, and return focus to the trigger. The phone menu needs our own Escape handler (GoWebFrameWidgets#166, `siteNav` in `home.go`).

### i18n (en, es)

- Every user-visible string, including aria labels, alt text, titles and meta, goes through `messages.go`, with an entry in **both** languages. The URL alone sets the language: `/` and `/es`, `/encores` and `/es/encores`. The server drops Accept-Language on purpose (GoWebFrameWerks#160).
- `<html lang>` matches the page, the language switch links to the same page in the other language, and hreflang alternates are present.
- Spanish copy avoids gendered self-reference. Numbers and dates use the locale's format (`num()`, `dayMonth()`).
- New page or route: add it to `routes` in `cmd/prebuild/main.go` (and the sitemap) so it is prerendered.

### Theme and colour mode

- **Dark is the default.** The site follows only an explicit choice, not the system setting, so server and client always agree.
- **No flash, ever.** `theme-flash.mjs` traces every frame from first paint until the client is ready and fails if the theme or background changes, with the system in light or dark and after choosing light.
- **Light without a flash:** choosing light sets the `ec-mode=light` cookie. `cmd/prebuild` renders every page in both themes, and `pages` serves the light variant to that cookie with `Vary: Cookie`.
- **Never `Set` a stored signal (`storage.LocalSignal`, the ModeToggle) during SSR.** Server storage is one process-global store, so it leaks into every later request (GoWebFrameWerks#178). Compute server values separately; see `newMode` in `ui/mode.go`.
- **Canvas:** `:root` carries the theme background and `color-scheme` (`rootDark`/`rootLight`). Nothing may show the browser's white.
- **Background transitions** on the shell are for toggling only. They must never run on load.

### Images

- **Lazy by default:** every `<img>` uses `lazy()` (`loading=lazy` and `decoding=async`) unless it is part of the largest paint. Then it is eager, and the first one also gets `fetchpriority=high` (`firstRow()` on `/encores`).
- **Check the largest-paint element** in Lighthouse (`lcp-lazy-loaded` must pass). Same-size thumbnails in one row can each be the largest paint.
- **Required attributes:** always set `width`/`height`, plus `srcset`/`sizes` through `sized()` where a `-phone` cut exists.
- **Measure downloads:** `images.mjs` shows what downloads before scrolling. Hidden images must not download.
- **Formats:** WebP is the master, already compressed (re-encoding saves only 6–20% and costs a generation of loss). New pictures go in as WebP: 1200px plus a 720px `-phone` cut. The JPEG fallback is generated by the build and never committed (`.gitignore`). Check with `curl -H 'Accept: image/png,*/*'` that you get `image/jpeg`.
- **Visual sweep:** `node tools/qa/shots.mjs <base>` scrolls every page (both themes, 1440 and 390) and fails on broken images, responses ≥400, console errors or overflow. It writes viewport tiles to `out/shots/` to look at.

### Performance

- **Lighthouse targets:** performance ≥ 90 (mobile with devtools throttling, and desktop), accessibility, best practices and SEO = 100. Current scores: mobile 98–100, desktop 93–95.
- **No per-request rendering or compression of pages.** `cmd/prebuild` renders every page and writes brotli (q11) and gzip (-9) siblings for pages, `public/` and `dist/`; the server only picks a file. Live SSR is a fallback (probes, `/_fw/`, unknown routes in a dev build).
- **First paint:** fonts for the first screen are preloaded. The largest paint is the headline text; keep it from waiting on the Wasm client.

### Server, resilience and logs

- **Protocols:** HTTP/1.1, HTTP/2 and HTTP/3. HTTP/3 is never fatal: it retries with backoff and sends `Alt-Svc: clear` while it is down.
- **Certificates:** three modes, chosen by environment (precedence in this order).
  - `ACME_DOMAINS`: Let's Encrypt via `cmd/server/acme.go`, with the account and certificates in the `/acme` volume. Both challenge types (TLS-ALPN on 443, HTTP-01 on 80) are served, and every name is requested at start so failures show in the log.
  - `TLS_CERT_FILE`/`TLS_KEY_FILE`: reload when the files change or on SIGHUP, and keep the old certificate on failure.
  - `TLS_SELF_SIGNED=1`: local testing only.
- **ACME testing:** test ACME changes against Pebble, never Let's Encrypt (its rate limits are real). Run `podman run -d --name pebble -p 14000:14000 -e PEBBLE_VA_ALWAYS_VALID=1 ghcr.io/letsencrypt/pebble`, then set `ACME_DIRECTORY=https://localhost:14000/dir` and `ACME_CA_FILE` to the copy of `/test/certs/pebble.minica.pem` taken from that container.
- **Shutdown:** SIGTERM withdraws readiness, drains for `DRAIN_DELAY`, then `DRAIN_TIMEOUT` cuts what remains; a second signal exits at once.
- **Load and crashes:** renders are capped (`MAX_INFLIGHT`, then 503 with Retry-After), and panics get a logged stack and a styled error page.
- **Validators:** embedded files get the build time as their modification time (`pages.Stamp`). Otherwise Wire's ETags don't change across same-size builds and returning visitors keep stale pages (GoWebFrameWire#187).
- **Logs:** JSON on stdout, one `request` line per request (method, path, proto, status, bytes, encoding, duration, request_id). Healthy probes log only at debug.
- **Container:** distroless, nonroot (uid 65532), read-only, all capabilities dropped. See `Dockerfile`, `docker-compose.yml` and `.env.example`.
  - The build stage runs on the build platform and cross-compiles only the server, so `linux/amd64,linux/arm64` builds need no emulation.
  - `.github/workflows/image.yml` tests, then pushes to GHCR from `main` and `v*` tags.
  - Never `pkill -x server` on the host: it also kills the container's `/server`. Kill by PID.
- **Tests:** server changes need Go tests in `cmd/server` or `pages`, and a run against the container (curl `--http1.1`, `--http2`, `--http3-only`, with and without `Accept-Encoding`).

### Security headers

- The CSP comes from Werks. Prerendered pages carry a per-build nonce for styles only; no inline script runs, so `script-src` has no nonce.
- The blog and editor routes widen the CSP for embeds (`mediaCSP`, Werks #207): frame-src is the YouTube nocookie and Vimeo players only. No inline `style=` attributes either, even in audited HTML: style-src is nonce-only.
- Never add inline scripts or event-handler attributes. `best-practices` = 100 and the CSP must report no violations (`theme-flash.mjs` and `pre`-style checks watch `securitypolicyviolation`).

## Conventions

- **Styling:** use the Widgets components and design tokens first. Manual CSS goes through `sheet(...)` / `css.Global` in `style.go`, uses tokens (`var(--fw-…)`), and stays small. No brown; colour accents come from the token palette.
- **Comments** say *why*, and cite the framework issue when code works around a framework gap.
- **Prose:** keep copy plain and specific. Earl's pronouns aren't stated: use "Earl" or "they".
- **Commits:** only commit or push when Earl asks. Creating the GitHub repo or deploying is outward-facing; confirm first.

## Hard constraints

- Never put Earl's private email anywhere public or in requests to outside services. The site's public address is `cam@earlcameron.com`.
- Never link or name the admin addresses of Earl's other services.
- Never commit secrets (TLS keys, `.env`).

## Framework issues: file them as you go

When you hit a bug, rough edge or gap in Werks, Widgets or Wire, file a GitHub issue on the right repo **without being asked**:

- `monstercameron/GoWebFrameWerks`
- `monstercameron/GoWebFrameWidgets`
- `monstercameron/GoWebFrameWire`

Include a minimal reproduction, what you expected, and the workaround you used, then cite the issue number in the workaround's code comment. Search first and comment on an existing issue rather than duplicating it.

Workarounds currently in the code (don't remove them until the issue is fixed):

| Issue | Workaround |
|---|---|
| Werks #160 | `urlLanguageOnly` drops Accept-Language |
| Werks #166, #167 | Precompressed pages and public files; `cacheControl` for fonts and images |
| Werks #174 | Never trust `dist/` after `fw dev`; the image build always rebuilds it |
| Werks #176 | Own HTTP/3 service and `altSvc` middleware |
| Werks #177 | `cmd/prebuild` + `pages` instead of `fw export` |
| Werks #178 | No stored-signal writes during SSR (`newMode`) |
| Werks #181, #182 | Theme from the `ec-mode` cookie: `requestMode` middleware + `WithRequestMode`; `cookieMode` split into `mode_wasm.go`/`mode_server.go` |
| Werks #183 | SSR tests carry `//go:build !js` |
| Widgets #148 | NavBar brand `AriaLabel` |
| Widgets #165 | Dark-first modes, mode cookie, prerendered theme variants |
| Widgets #166 | Escape handler on the NavBar root |
| Widgets #169 | Score rows: visible text is the name, activity via `aria-describedby` |
| Wire #186 | Own access log; Wire's record filtered by `quietWire` |
| Wire #187 | `pages.Stamp` gives embedded files a build-time modification time |
| Werks #194, Wire #191 | `cmd/prebuild/jpeg.go` makes a JPEG next to every WebP; `negotiateImage` serves it at the same URL when `Accept` lacks `image/webp` (`Vary: Accept`) |
| Wire #189 | `pages` wraps `compresshttp.File` for status, cache policy and `Vary: Cookie` |
| Wire #22 | Own `shedder` for plain HTTP (503 + Retry-After) |
| Werks #159 | No generic `head.Link`: the feed is linked visibly on `/blog` instead of autodiscovered |
| Werks #196 | `proseHTML` extends `sanitize.DefaultPolicy` with ids, classes, lazy-image attributes and figure/del/sup/sub/kbd |
| Werks #197, #198 | goldmark for Markdown; argon2id and TOTP in `blog/auth.go` |
| Werks #199 | `jsonCodec` in `ui/app.go` passed to `app.WithBootCodec` |
| Werks #200 | `ui.KeepModeInURL` wraps `history.pushState` to keep `?mode=` |
| Werks #201 | `ui.AdminSession` HTTP middleware puts the session in the request context for RPC handlers |
| Werks #203 | Reactive branches render with the renderer's context: re-bind the language inside them (`withLang(ctx, l)` in `BlogListPage`) |
| Werks #204 | `fw dev` corrupts precompressed HTML: audit blog and home pages against the container |
| Widgets #172 | Pictures are inserted at the end of the post, not at the caret |
| Widgets #173 | The full-screen picture viewer is our own `<dialog>`: the gallery's lightbox crops and only opens from its own grid |
| Widgets #174 | The editor's Add to gallery button is rebuilt (with focus restored) when its order badge changes, because an empty badge still draws |
| Werks #205 | The viewer's open state is kept in step with the dialog by hand (`ShowModal`, the `close` event, contents only while open) |
| Werks #206 | Prose chunks are wrapped in a `display: contents` div because `RawHTML` needs a parent; prose rules target the chunk's children |
| Werks #207 | `mediaCSP` (`cmd/server/media.go`) rewrites the CSP header on /blog, /es/blog and /admin to add frame-src (YouTube nocookie, Vimeo player), media-src and img-src |
| Werks #208 | The YouTube/Vimeo player is written with `sanitize.TrustedHTML` after `trustedEmbed` checks its address; focus goes to its wrapper |
| Widgets #175 | Code is highlighted on the server (chroma) and drawn as classed spans by `codeBlock`, not `widgets.CodeBlock` |
| Widgets #176 | The video player and click-to-load embed are hand-built in `ui/blog_blocks.go` |
| Widgets #177 | Chart series get no `Key`, so they take `--fw-chart-1..3` (set to cobalt, red and yellow) in order |

## Blog and editor

- **Routes.** Public: `/blog`, `/blog/tag/{tag}`, `/blog/{slug}` and the `/es/...` copies (Spanish chrome; posts are English and marked `lang="en"`). Editor: `/admin/login`, `/admin/setup?token=`, `/admin/posts`, `/admin/posts/{id|new}`. The server also answers `/blog/feed.xml`, `/blog/img/<hash>.webp` and a `/sitemap.xml` with the posts added. None of these are prerendered: `isLivePath` sends `/blog`, `/es/blog` and `/admin` to the app.
- **Data.** `DATA_DIR` (default `./data` locally, `/data` in the image; a volume in compose and in `podman run -v ec-data:/data`). It holds `blog.db` (SQLite, WAL) and `images/`. Back it up; the image is disposable.
- **First run.** With no author, the server logs a one-time setup link (valid an hour, in memory, replaced on restart) and writes it to `DATA_DIR/setup-link.txt`. In the container: `podman logs ec | grep setup` or `podman exec ec /server blog-setup-link`. `fw dev` discards server output (Werks #161), so read the file there.
- **Lost password or authenticator:** `server blog-reset` (posts stay), then restart and use the new setup link.
- **Security.** Passwords are argon2id; codes are RFC 6238 with replay protection; sessions are random tokens stored as SHA-256 hashes in an HttpOnly, Secure, SameSite=Lax cookie (30 days, 7 idle). Five failures in 15 minutes lock sign-in with a growing delay. `AdminSession` marks `/admin*` `no-store` and `noindex` and redirects signed-out visitors; every editor procedure checks the session again. Post HTML is rendered without raw HTML and sanitised again on render (`proseHTML`).
- **Pictures** are decoded, EXIF-rotated, fitted to 2400px (sharp full screen), and stored as WebP (q82) plus a JPEG, named by content hash and served `immutable`; JPEG goes to browsers without WebP. Pictures wider than 1200px also get `<hash>-1200.webp/.jpg`, which pages use in `srcset`; for older uploads without a copy, the server serves the full size under that name.
- **Picture layouts in posts** (`blog/media.go`). A paragraph that holds only pictures is laid out, not inlined: one picture is a figure (`![alt](url "caption")`); several (one per line) are a gallery; one followed by `{.banner}` is a banner as wide as the cover. A picture inside a sentence or a link stays inline. The renderer swaps those paragraphs for markers, so a post arrives as `[]BlogBlock` (HTML chunks and picture blocks) and the page renders pictures as components; the feed gets plain `<figure>`s. The editor's picture library has Insert, Banner and Add to gallery (with the order shown as a badge), plus Insert gallery.
- **Code blocks** (`blog/code.go`, `ui/blog_blocks.go`). A fenced block is highlighted on the server with chroma into a fixed set of token classes (`data-t` = k, t, f, s, n, c, m, g, a, i, d, h), coloured in `picGlobals` for the dark code ground; keep every colour at 4.5:1 or better on `--fw-code-bg`. The info string takes the language, an optional `title="file.go"` and lines to mark, `{3,6-7}`. Each block has Copy (Widgets `ds.Copy`, with a polite "Copied") and is a focusable, labelled scroll region. Code with no lexer is plain text.
- **Charts** (`blog/chart.go`). A ```` ```chart ```` fence holds `key: value` settings (`blog.ChartSettings`; `ui/admin.go` mirrors them in `chartSettings`, so keep the two in step), a blank line, then a table with a header row: CSV, TSV or Markdown. Types: bar, line, area, pie, donut, radar. They are drawn with Widgets `charts` and each has Show data. A fence that doesn't parse shows the error with its line number and the source, so a typo never drops content. The feed and the prerender get a `<table>`.
- **Video** (`blog/video.go`, `videos.go`, `cmd/server/media.go`). A lone picture whose address is a YouTube (watch, youtu.be, shorts, embed, live, with `t=`), Vimeo or `.mp4`/`.webm` link is a video. An embed is the poster (fetched once from i.ytimg.com and kept in `data/embeds`) plus a play button that links to the provider; pressing it loads the youtube-nocookie or Vimeo (dnt) player and moves focus there, so reading a post makes no third-party request. Uploaded videos (MP4/WebM, up to 200 MB, checked by magic bytes, not transcoded) live in `data/videos` and are served with Range support and immutable caching. Shorts are 9:16.
- **The viewer** (`ui/blog_media.go`). Every figure, banner, gallery picture and the cover is a link to the full-size file that opens one full-screen viewer per page, holding every picture in order. It is a native `<dialog>` opened with `showModal()`, so it gets the focus trap, Escape, an inert page and focus return. It has arrow keys, Home and End, swipe, a tap outside the picture to close, "n of total" announced politely, and the two neighbours preloaded. Its contents exist only while it is open, and it is always dark. Keep new picture features inside it rather than adding a second viewer. Build the server with `-tags=nodynamic` (the Dockerfile does): otherwise the WebP library links the binary dynamically via purego and the distroless image can't start it.
- **Background work in the editor** starts from the page's context (`editor.ctx`), never a control's inside `h.If`/`h.IfElse`, and reads signals with `rx.Untracked()`, never `Get(nil)` (that panics in dev builds and leaves `busy` stuck; Werks #195).

## URL state

- The colour mode lives in `?mode=light|dark` (none means the visitor hasn't chosen; dark is the default). The server renders from it ahead of the cookie (`pages.RequestMode`), the toggle writes it with `replaceState`, and `ui.KeepModeInURL` adds it to every client navigation by wrapping `history.pushState` (the router drops the query string; Werks #200).
- The language lives in the path (`/es/...`), one URL per language for search engines. `?lang=es|en` redirects to that path, keeping other parameters (`langParam`, in front of everything).

## Known false alarms

- An axe run against `fw dev` can crash mid-hot-reload with `null.documentElement`. That isn't a bug; audit the container instead.
- **Test state leaks between runs.** Clear cookies **and** local storage between theme passes (`audit.mjs` does), or a stored choice from the previous pass changes the next page's theme.
- **Synthetic Enter:** CDP key events need `text: "\r"` for Enter to activate a button.

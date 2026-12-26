# AGENTS.md

Instructions for coding agents (Claude Code, Codex and others) working in this repository. Work isn't finished until the checks under **Definition of done** pass.

## What this is

Earl Cameron's personal site, and a showcase of shipping software by directing coding agents. It is built with Earl's own Go and WebAssembly stack:

- **GoWebFrameWerks** (Werks) v1.27.1: the framework (`app`, `h`, `css`, `rx`, `router`, `i18n`, `head`).
- **GoWebFrameWidgets** (Widgets) v0.22.1-0.20261225174722-cb3decb1708c (commit `cb3decb170`): components and design tokens (`kit`, `widgets`, `ds`, `charts`).
- **GoWebFrameWire** (Wire) v0.5.0: the server layer (admission, drain, health, `compresshttp`).

The audience is recruiters (a 30-second skim on a phone), hiring managers and engineers.

## Toolchain

- Go 1.28rc1 through mise. Prefix every Go command with:
  `eval "$(mise env -s bash)"; export GOTOOLCHAIN=local GOFLAGS=-mod=mod`
- Node 22 through mise (`mise exec node@22 -- …`) for the browser checks. They also need `google-chrome-stable`.
- Containers use rootless **podman**, because the docker socket isn't available. Use `podman build --format docker …`; the OCI format drops HEALTHCHECK.
- Shell gotcha: `cd dir && cmd &` runs the `cd` in a background subshell, so later commands don't run in `dir`. Use absolute paths.

## Layout

| Path | What |
|---|---|
| `ui/` | The app: routes (`app.go`), pages (`home.go`, `encores.go`, `notfound.go`), the score chart (`score.go`), styles (`style.go`), theme tokens (`theme.go`), copy in both languages (`messages.go`), colour mode (`mode*.go`), images (`images.go`) |
| `glyph/` | 57 SVG glyphs with animations (headed for Widgets as `widgets/glyph`) |
| `chat/`, `ui/chat*.go` | The private chat page (server side, and its page, API and styles) |
| `cards/` | What the chat's cards and the notebook hold, shared by server and client |
| `textdiff/` | Comparing two texts, shared by server and client |
| `ui/services.go` | The services page and its brief form |
| `ui/blog*.go`, `ui/admin.go`, `ui/workspace*.go` | The blog (`blog.go`, styles in `blog_style.go`), the editor (`admin.go`), the shared Workspace shell & header (`workspace_header.go`, `workspace_style.go`), the RPC API (`blogapi.go`) and its server handlers plus session/token middleware (`blog_server.go`, server-only) |
| `blog/` | Server-only blog & auth backend: SQLite store, argon2id + TOTP sign-in, sessions, scoped `api_tokens` (`jobs:mcp`, `watch:upload`), Markdown, picture processing, Atom/RSS feed. `validate.go` is the only file without a build tag; keep the Wasm client from importing the package (it pulls `regexp` and Unicode tables) |
| `jobs/`, `ui/jobs*.go` | Job Search OS: SQLite store (`jobs.db`), 58-tool Streamable HTTP MCP server (`POST /jobs/mcp`; its `jobs:mcp` tokens also open `GET /jobs/resume/*` and `GET /jobs/workflow/file`), deterministic résumé ATS/autofill/preview verification, PDF/DOCX/TXT export, the search report (`report.go`), and all Workspace `/jobs/*` views |
| `watch/`, `ui/watch*.go` | Screening Room: room-scoped guest cookies, SSE sync hub, upload/subtitle pipeline, `/watch`, `/es/watch`, `/watch/{code}`, and `/watch/admin` |
| `content/` | The Encores favourites (data) |
| `cmd/client`, `cmd/private`, `cmd/watch` | The three Wasm entries: public pages (`fw.json`), owner Workspace (`fw.private.json`), and Screening Room (`fw.watch.json`) |
| `deploy/` | Production reverse-proxy templates and droplet pull-deploy scripts (`ec-autoupdate.sh`, `ec-deploy-release.sh`) |
| `cmd/prebuild` | Build step: prerenders every page (both languages, both themes, and the 404s) and writes `.br`/`.gz` siblings |
| `pages/` | Serves the prerendered pages: variant by `?mode=` or cookie (`RequestMode`), ETag/304 |
| `cmd/server` | The production server: h1/h2/h3, TLS, compression negotiation, resilience, logs |
| `public/` | Fonts, images, icons, robots, sitemap |
| `tools/qa/` | Browser checks: `run.sh` runs all of them |
| `docs/` | How each part works, and what must stay true |

## Read before you change

| Area | Document |
|---|---|
| Any page: layout, accessibility, languages, themes, images, speed, server | [docs/quality.md](docs/quality.md) |
| Services page, the two bundles, addresses | [docs/site.md](docs/site.md) |
| Blog and editor | [docs/blog.md](docs/blog.md) |
| Chat, notebook, canvases | [docs/chat.md](docs/chat.md) |
| Anything that looks like a detour around a framework | [docs/workarounds.md](docs/workarounds.md) |

## Commands

```bash
# Fast check (run after every change)
go vet ./... && GOOS=js GOARCH=wasm go vet ./ui ./cmd/client ./cmd/private ./cmd/watch \
  && GOOS=js GOARCH=wasm go build -o /dev/null ./cmd/client \
  && go test -tags=nodynamic ./...

# Dev server with hot reload on 127.0.0.1:3000
# (its build goes to .fw/dev; dist/ keeps the last production build)
fw dev

# Production pipeline (the Dockerfile does exactly this)
fw build --profile release \
  && fw --config fw.private.json build --profile release \
  && fw --config fw.watch.json build --profile release \
  && go run -tags=production ./cmd/prebuild \
  && go build -tags=production,nodynamic -o server ./cmd/server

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

A change is done when the fast check passes, the container is rebuilt, `tools/qa/run.sh` passes, and you have looked at the result (screenshots in `tools/qa/out/`). Changes to the chat also need its Go tests and browser suites; [tools/qa/README.md](tools/qa/README.md) says how to run them.

## Releases and auto-deploy

Production deploys on `www.earlcameron.com` are driven strictly by **annotated semver git tags (`vX.Y.Z`)** on `main` — never by `latest` and never by manual SSH rebuilds.

### Cutting a release (only when Earl asks)

```bash
# 1. Commit cleanly on main (no side branches or worktrees unless asked)
git status --short

# 2. Create an annotated semver tag (bump patch/minor/major from latest v* tag)
git tag -l 'v*' --sort=-v:refname | head -n 5
git tag -a vX.Y.Z -m "vX.Y.Z: short summary"

# 3. Push main and the tag to trigger CI, GHCR publish, GitHub Release, and auto-deploy
git push origin main vX.Y.Z
```

### How auto-deploy works

1. **CI & Image Publish (`.github/workflows/image.yml`):** Pushing `vX.Y.Z` runs `go vet` (native + all three Wasm entries) and `go test -race -tags=nodynamic ./...`, builds and smoke-tests the hardened `linux/amd64` container, then pushes the multi-arch manifest (`ghcr.io/monstercameron/earlcameroncom2027:vX.Y.Z`) to GHCR.
2. **Release & Webhook:** The `release` job creates the GitHub Release and sends an authenticated empty `POST` to `https://www.earlcameron.com/internal/deploy-hook` using the `EC_DEPLOY_HOOK_SECRET` Actions secret.
3. **Health-gated Droplet Rollout (`deploy/ec-autoupdate.sh` → `deploy/ec-deploy-release.sh`):** The webhook receiver on the droplet runs `/usr/local/bin/ec-autoupdate.sh` (also run daily by `ec-autoupdate.timer` as a fallback). It fetches git tags into `/opt/earlcameron2027/src`, verifies the newest `v*` tag is published on GHCR, records `.previous-tag`, pins `ghcr.io/monstercameron/earlcameroncom2027:vX.Y.Z` in `/opt/earlcameron2027/compose.yaml`, pulls, recreates `earlcameron2027`, blocks until `/server healthcheck` reports `healthy`, and then prunes older `earlcameroncom2027` images so only the live release and the single `.previous-tag` backup remain on disk.
4. **Rollback:** Re-run `sh /opt/earlcameron2027/src/deploy/ec-deploy-release.sh "$(cat /opt/earlcameron2027/.previous-tag)"` on the droplet, or cut a new `vX.Y.(Z+1)` tag reverting the change.

## Conventions

- **Workflow:** work directly on `main` (no worktrees or side branches unless Earl asks).
- **Styling:** use the Widgets components and design tokens first. Manual CSS goes through `sheet(...)` / `css.Global` in `style.go`, uses tokens (`var(--fw-…)`), and stays small. No brown; colour accents come from the token palette.
- **Comments** say *why*, and cite the framework issue when code works around a framework gap.
- **Prose:** keep copy plain and specific. Earl's pronouns aren't stated: use "Earl" or "they".
- **Commits & releases:** only commit, tag, or push when Earl asks. Creating a GitHub repo or cutting a release tag deploys to production; confirm first.

## Hard constraints

- Never commit secrets (keys, TLS files, `.env`) or personal data. Test data is made up, and addresses in it use `example.com` and documentation or private ranges.
- The site's public address is `cam@earlcameron.com`. No other address of Earl's belongs in the repository or in requests to outside services.
- Don't name or link to private or admin addresses of other services.
- Text from strangers, pages and connectors is untrusted. Keep the guards described in [docs/chat.md](docs/chat.md#security-and-privacy) for every new tool.

## Framework issues

File a bug, rough edge or gap in Werks, Widgets or Wire as an issue on its repository, with a minimal reproduction, what you expected and the workaround you used. Search first, and comment on an existing issue rather than duplicating it. Then name the issue in the workaround's code comment and in [docs/workarounds.md](docs/workarounds.md).

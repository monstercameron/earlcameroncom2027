# Unified Workspace Plan: Job Search OS + Screening Room inside `earlcameroncom2027`

> Last updated: 2026-12-25
> Goal: Port [`job-search`](https://github.com/monstercameron/job-search) and [`synchronized-video-streaming`](https://github.com/monstercameron/synchronized-video-streaming) natively into `earlcameroncom2027` using **GoWebFrameWerks**, **GoWebFrameWidgets**, and **GoWebFrameWire**, with redesigned UIs/flows and unified auth tied directly into the blog & chat session tokens.

---

## 1. Unified Auth & Token Architecture

All personal apps share the existing single-owner Argon2id + TOTP identity in `blog.db` (`ec_admin` HttpOnly cookie + `OwnerCookie` UI hint):

| Tier | Credential | Scope | Routes |
|---|---|---|---|
| **1. Owner Session** | Existing `ec_admin` cookie (`blog.db`) | Full owner access — **automatically acts as Watch Admin** (retires Screening Room's separate `ADMIN_PASSWORD`) | `/hub`, `/admin/*`, `/chat/*`, `/jobs/*`, `/watch/admin`, plus host/admin powers inside `/watch/*` |
| **2. Guest Room Session** | New `ec_watch_guest` HttpOnly cookie (SHA-256 hashed in `watch.db`) | Scoped **only** to the joined Watch room (play-pause/chat/reactions/subtitles/media fetch for that room); zero access to `/hub`, `/admin`, `/chat`, `/jobs`, or `/watch/admin` | `/watch`, `/watch/{code}`, `/watch/api/rooms/{code}/*` |
| **3. Scoped Owner API Tokens** | New `api_tokens` table in `blog.db` (minted/revoked in `/admin/security` with TOTP session + password confirm, stored as SHA-256 hash) | Granular bearer scopes (`jobs:mcp`, `watch:upload`) for Claude Code & CLI tools | `POST /jobs/mcp`, `POST /watch/api/upload` |

- **In-process Glimmer bridge**: Because `/chat` runs in the same Go binary, Glimmer can query/assist `jobs.Store` and enrich `watch` movie metadata directly in-process when signed in (no extra API key).
- **Three Wasm Bundles (`cmd/server/apps.go`)**:
  1. `cmd/client` (`fw.json`) — **Public site** (`/`, `/es`, `/encores`, `/services`, `/blog/*`): 0 KB added.
  2. `cmd/private` (`fw.private.json`) — **Owner Workspace** (`/hub`, `/admin/*`, `/chat/*`, `/jobs/*`, `/watch/admin`): strictly behind `ec_admin`, `Cache-Control: no-store`, uncompressed (BREACH-safe).
  3. `cmd/watch` (`fw.watch.json`) — **Screening Room** (`/watch`, `/watch/{code}`): lightweight guest + host bundle (`hls.js` loaded on demand), never ships `/admin`, `/chat`, or `/jobs` code; YouTube CSP headers applied **only** to `/watch/*`.

---

## 2. Unified Workspace Shell (`/hub`)

- Signed-in sessions show a single **Workspace** nav entry leading to `/hub` + a shared **`widgets.NavRail`** (desktop) / **`widgets.BottomBar`** (mobile) + **`widgets.Spotlight` (`Ctrl+K`)** quick-jump.
- **Hub (`/hub`)** (`widgets.DashboardGrid`):
  - **Jobs**: follow-ups due today, upcoming interviews, unreviewed leads count.
  - **Chat**: recent Glimmer threads + live PC/WireGuard status.
  - **Watch**: site lock switch (`kit.Switch`), active rooms/viewers, 1-click "Start Screening".
  - **Blog**: drafts / scheduled / published posts.
- **Workspace Rail**: `Hub` · `Chat` · `Notebook` · `Jobs` · `Watch` · `Blog Editor` · `Security & Tokens`.

---

## 3. Redesigned Job Search OS (`/jobs/*`)

Port `review-app`'s Go domain logic (5-part scoring, ATS hard/soft résumé rules, evidence checks, `fpdf` PDF + Go `.docx` export, MCP tools) onto **`modernc.org/sqlite`** (lossless import of `job_search.sqlite3`) and consolidate 15+ scattered pages into **6 cohesive GoWebFrameWerks + Widgets flows**:

1. **Command Deck (`/jobs`)**: `widgets.DashboardFlow` — overdue follow-ups, upcoming interviews, active prep queue, quick "Add Lead" / "Start Triage".
2. **Triage Queue (`/jobs/triage`)**: keyboard-driven 1-by-1 lead review (`J`/`K`, `A` prepare, `X` dismiss w/ undo), 5-part score (`charts.ShareBar`), matched/missing skill chips (`kit.Chip`), posting reader.
3. **Pipeline (`/jobs/pipeline`)**: switchable **Data Table** (`widgets.DataTable` + `widgets.FilterBar` + URL-synced params + `widgets.Pagination` + `widgets.SelectionBar`) and **Stage Board** (`widgets.Board` + `widgets.StatusPipeline`: `Research → Preparing → Applied → Interview → Offer / Closed`).
4. **Job Workspace (`/jobs/{id}`)**: `widgets.Tabs` — **Overview & Fit** · **Timeline & Comms** · **Tailored Résumé & Evidence** (`widgets.ChangeReview` diff vs. base résumé + ATS audit + PDF/DOCX/TXT downloads) · **Interview Prep** (+ "Open in Glimmer Chat").
5. **Profile & Résumé Studio (`/jobs/profile`)**: structured editor (`widgets.Accordion`, `widgets.Repeater`, `widgets.SortableList`) + live base-résumé preview.
6. **Analytics & Data (`/jobs/metrics`, `/jobs/data`)**: native `charts` (`charts.Sankey`/`Bar` funnel, `charts.RangeBand` 95% CI A/B résumé comparison, `charts.XY` weekly velocity, `charts.ShareBar` market mix, skill gaps) + SQLite export/import & `/jobs/mcp` token status.

---

## 4. Redesigned Screening Room (`/watch/*` & `/watch/admin`)

Port `synchronized-video-streaming` cleanly into Go (`watch/` package + `cmd/watch` Wasm bundle) and retire the `screening-app-1` Node.js container:

- **Backend (`watch/`)**:
  - `/data/watch/watch.sqlite` (`modernc.org/sqlite`) with rooms, members, messages, media, media_meta, room_progress, youtube_videos, settings.
  - Go SSE sync hub (`Last-Event-ID` catch-up, `15s` keepalives on `GoWebFrameWire`) preserving exact v0.2.6 clock-sync math (scheduled play anchor, `0.96x–1.04x` drift nudge, hard seek, anyone pauses / host plays & seeks, ask host, pause me / rejoin, restart position preservation).
  - Dedicated raw HTTP handlers bypassing `maxRPCBodyBytes`: streaming uploads (`POST /watch/api/upload`, `MEDIA_QUOTA_GB`, `MAX_UPLOAD_GB`) and authorized media serving (`X-Accel-Redirect: /_watch_media/...` in Nginx, `http.ServeContent` in `fw dev`).
  - Static `ffmpeg` + `ffprobe` binaries copied into `distroless/static` for MKV probing & embedded `.srt`/`.vtt` extraction; Glimmer handles "Find details" enrichment in-process.
- **UI (`cmd/watch` + `/watch/admin` in `cmd/private`)**:
  - **Lobby (`/watch`)**: Guest waiting room (live SSE auto-unlock) + Join Room (`kit.PinInput` / room code + display name). Signed-in owner bypasses lock, gets inline lock toggle, Create Room, Resume Active Room.
  - **Theater Room (`/watch/{code}`)**: Custom Go/Wasm theater player (`ui/watch_player*.go`) with on-demand `hls.js` + YouTube IFrame JS interop, styled WebVTT/SRT subtitle overlay, floating reactions / fullscreen chat bubbles, and responsive side rail / mobile bottom sheet (`widgets.Panel` + `widgets.BottomBar` + `widgets.Tabs`: **Chat** via `widgets.Conversation`, **People** via `widgets.AvatarGroup`, **Library** via `widgets.UploadQueue` + `widgets.FileDrop`, **Subtitles & Sync** via `kit.Slider`).
  - **Watch Admin (`/watch/admin`)**: Site lock toggle, active rooms & moderation, quota/retention settings.

---

## 5. Milestones

- [x] **Milestone 0 — Framework Upgrade & Workaround Cleanup**: Upgraded `GoWebFrameWerks` (`v1.21.0 → v1.27.1`), `GoWebFrameWidgets` (`v0.21.0 → cb3decb1708c`), verified `GoWebFrameWire` (`v0.5.0`), replaced previous workarounds with native fixes (`-148` net LOC), reinstalled `fw.exe`, updated `Dockerfile`, passed full vet/tests/release builds.
- [ ] **Milestone 1 — Unified Auth, Hub Shell & 3-Bundle Plumbing**: Shared owner auth + `api_tokens` table, `/hub` dashboard, `NavRail` / `BottomBar` / `Spotlight` (`Ctrl+K`), `cmd/watch` + `fw.watch.json` routing.
- [ ] **Milestone 2 — Job Search OS (`/jobs/*`)**: Port `jobs/` to `modernc.org/sqlite`, `/jobs/mcp`, Glimmer bridge, build all 6 redesigned Werks/Widgets/Charts views, test with live `job_search.sqlite3`.
- [ ] **Milestone 3 — Screening Room (`/watch/*` & `/watch/admin`)**: Port `watch/` backend + SSE sync hub + media/subtitle pipeline, build `cmd/watch` theater & lobby UI + `hls.js`/YouTube interop, stress-test multi-client clock sync.
- [ ] **Milestone 4 — Docker, Nginx Cutover & Data Migration**: Add `cmd/watch` + static `ffmpeg`/`ffprobe` to Dockerfile/CI, migrate `job_search.sqlite3` + `/srv/screening`, add scoped Nginx `/_watch_media/` & upload blocks, redirect `watch.earlcameron.com → www.earlcameron.com/watch`, retire `screening-app-1`.

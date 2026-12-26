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

- Signed-in sessions show a single **Workspace** nav entry leading to `/hub`. Every Workspace page has the same header (`ui/workspace_header.go`): the name and a back link, the section switcher, the page's own controls, **`widgets.CommandPalette` (`Ctrl+K`)**, theme and sign-out. Below 64rem the switcher is a drawer; phones also have a **`widgets.BottomBar`**, except in Chat and the notebook, where the composer is.
- **Hub (`/hub`)** (four tiles):
  - **Jobs**: follow-ups due today, upcoming interviews, unreviewed leads count.
  - **Chat**: recent Glimmer threads + live PC/WireGuard status.
  - **Watch**: site lock switch (`kit.Switch`), active rooms/viewers, 1-click "Start Screening".
  - **Blog**: drafts / scheduled / published posts.
- **Workspace Rail**: `Hub` · `Chat` · `Notebook` · `Jobs` · `Watch` · `Blog Editor` · `Security & Tokens`.

---

## 3. Redesigned Job Search OS (`/jobs/*`) — Locked 10-Point UX Spec

Port `review-app`'s full Go domain logic (5-part scoring, ATS hard/soft résumé rules, evidence checks, `fpdf` PDF + Go `.docx` + `.txt` export, application logs, interview prep, research queue, searches, full MCP toolset) onto **`modernc.org/sqlite`** (`/data/jobs/jobs.db`, 100% lossless compatibility with `job_search.sqlite3` + `applications/`):

1. **Default Landing (`/jobs`)**: **Jira-style Kanban board** with **6 columns all visible** (`Leads` → `Preparing` → `Applied` → `Screening` → `Interviewing` → `Offer/Closed`), color-coded columns & score badges (emerald `80+`, amber `60–79`, rose `<60`/overdue), drag-and-drop card moves, and keyboard shortcuts (`J`/`K`, `/`, `Esc`, `N`).
2. **Job Detail Flow**: **Slide-over Jira detail drawer** on the right (keeps board visible) + **Expand to full page** (`/jobs/{id}`) with tabbed workspace (**Overview & Fit**, **Timeline & Activity**, **Tailored Résumé & Evidence**, **Interview Prep & Answers**).
3. **Navigation Views**: **Board** (`/jobs`) · **List Table** (`/jobs/list`) · **Triage Queue** (`/jobs/triage`) · **Profile & Résumé Studio** (`/jobs/profile`) · **Analytics / Metrics** (`/jobs/metrics`) · **Data & MCP** (`/jobs/data`).
4. **Filtering & Density**: Jira filter bar (debounced search, Work Arrangement, Min Match Score, Priority, Follow-up Due, Sort) synced to URL params + toggleable **Compact / Detailed** cards.
5. **Glimmer Integration**: **Passive AI tools only** — Glimmer in `/chat` can query/update `jobs.Store` in-process; `/jobs` UI stays strictly deterministic with zero AI buttons.
6. **External MCP**: Full Streamable HTTP MCP at `POST /jobs/mcp`, gated by scoped bearer tokens (`jobs:mcp` from `/admin/security`), carrying all `review-app` tools + audit log.
7. **Résumé & ATS Studio**: Interactive Profile & Base Résumé studio + per-job Tailored Résumé tab with live ATS hard/soft check panel, side-by-side diff vs. base résumé (`widgets.ChangeReview`), and 1-click PDF/DOCX/TXT downloads.
8. **Analytics & Data**: Native `GoWebFrameWidgets/charts` (`Bar`, `Sankey`, `RangeBand` 95% CI A/B résumé tests, `XY`, `ShareBar`) + built-in SQLite + `applications` zip import/export, migrating live PC `job_search.sqlite3` to dev and droplet.

---

## 4. Redesigned Screening Room (`/watch/*` & `/watch/admin`) — Locked 10-Point UX Spec

Port `synchronized-video-streaming` (`v0.2.6`) cleanly into Go (`watch/` package + `cmd/watch` 3rd Wasm bundle + `/watch/admin` inside `cmd/private`) and **retire `screening-app-1` + remove the `watch.*` subdomain** completely (everything moves to `/watch/...`):

1. **Dual-Mode Lobby (`/watch`)**: Guests see the Lock/Waiting Room (live SSE auto-unlock) or Join-by-Code + Name; signed-in owner (`ec_admin`) bypasses lock automatically and gets inline Lock toggle, Create Room (random or custom code), Active Rooms, and Library shortcut.
2. **Auth & Room Access**: Owner `ec_admin` = automatic Admin (retiring `ADMIN_PASSWORD`); site-wide Lock switch + random/custom room codes + room-scoped guest cookie (`ec_watch_guest`) + optional per-room PIN/approval gate.
3. **Theater Layout (`/watch/{code}`)**: Review and use the current v0.2.6 UI (desktop cinema stage + side panel, portrait phone top video + bottom sheets, landscape/fullscreen video + floating chat bubbles & reactions) as the structural guide while elevating UI/UX with `GoWebFrameWidgets`, design tokens, and typed `css.*`.
4. **Media Pipeline & Sources**: Full parity — uploaded MP4/MKV + adaptive HLS (`hls.js` lazy-loaded with Auto / Data Saver / fixed quality) + YouTube rooms + static `ffmpeg`/`ffprobe` in Docker for probing & automatic embedded subtitle extraction + `X-Accel-Redirect` (`/_watch_media/`) behind Nginx.
5. **Playback & Sync Permissions**: Keep v0.2.6 default (`Anyone pauses, host plays/seeks` + Ask Host + Pause Me / Rejoin + buffering notices + smooth clock-offset sync) AND add a per-room Host toggle for `Strict Host-Only` or `Shared Controls`.
6. **Chat & Reactions**: Keep full v0.2.6 chat (`@mentions`, `@everyone`, drifting emoji reactions, fullscreen speech bubbles + tap-to-reply) AND add timestamped spoilers/replies + sound toggle + optional `Hide overlays` focus button.
7. **Subtitles & Styling**: Full v0.2.6 per-viewer live subtitle engine (delay, duration, size, position, color, outline, font persisted per device) + host `.srt`/`.vtt` upload (Win-1252 → UTF-8) + auto-extracted MKV/MP4 tracks + preset styles (`Cinema` / `High-Contrast` / `Minimal`).
8. **Library, Uploads & AI Metadata**: Streaming multi-GB upload queue (`widgets.UploadQueue`), Rescan, storage quota meter, poster cards, per-room resume bookmarks, `Find details` powered by in-process Glimmer, and `watch:upload` scoped bearer-token CLI upload support.
9. **i18n & Mobile Ergonomics**: Full English & Spanish i18n (matching site EN/ES + guest language picker on `/watch`), low-end phone mode (auto + manual toggle), iOS/Android keyboard-safe layout, and reduced-motion support.
10. **Watch Admin & Cutover**: Full `/watch/admin` inside Workspace (global lock switch, live rooms + kick/transfer/close, quota & idle-room retention controls), migrate `/srv/screening` media, retire `screening-app-1`, and remove `watch.*` completely in favor of `www.earlcameron.com/watch/...`.

---

## 5. Milestones

- [x] **Milestone 0 — Framework Upgrade & Workaround Cleanup**: Upgraded `GoWebFrameWerks` (`v1.21.0 → v1.27.1`), `GoWebFrameWidgets` (`v0.21.0 → cb3decb1708c`), verified `GoWebFrameWire` (`v0.5.0`), replaced previous workarounds with native fixes (`-148` net LOC), reinstalled `fw.exe`, updated `Dockerfile`, passed full vet/tests/release builds.
- [x] **Milestone 1 — Unified Auth, Hub Shell & 3-Bundle Plumbing**: Shared owner auth + `api_tokens` table, `/hub` dashboard, shared header / `BottomBar` / `CommandPalette` (`Ctrl+K`), Editor + Chat inside Workspace, `cmd/watch` + `fw.watch.json` routing.
- [x] **Milestone 2 — Job Search OS (`/jobs/*`)**: Ported `jobs/` to `modernc.org/sqlite` (all 28 tables + 32 MCP tools), `/jobs/mcp` bearer-token auth + audit log, passive Glimmer `/chat` tools, all 6 Jira-style Werks/Widgets/Charts views, seeded live `job_search.sqlite3` in dev.
- [x] **Milestone 3 — Screening Room (`/watch/*` & `/watch/admin`)**: Ported `watch/` Go backend + SSE sync hub + media/subtitle pipeline + room-scoped guest cookies + `watch:upload` bearer token, built `cmd/watch` zero-rerender theater & lobby UI + Low-End Phone Mode + EN/ES i18n + `/watch/admin`.
- [ ] **Milestone 4 — Docker, Nginx Cutover & Data Migration**: Add static `ffmpeg`/`ffprobe` to Dockerfile, migrate `job_search.sqlite3` + `/srv/screening`, add scoped Nginx `/_watch_media/` & upload blocks, remove `watch.*` and retire `screening-app-1`.

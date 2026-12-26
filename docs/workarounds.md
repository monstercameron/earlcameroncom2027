# Framework workarounds

The site doubles as a proving ground for its frameworks. Faults found here become issues in [GoWebFrameWerks](https://github.com/monstercameron/GoWebFrameWerks/issues), [GoWebFrameWidgets](https://github.com/monstercameron/GoWebFrameWidgets/issues) or [GoWebFrameWire](https://github.com/monstercameron/GoWebFrameWire/issues), each with a minimal reproduction, and the code comment beside a workaround names its issue.

Don't remove a workaround until its issue is fixed. "Fixed" means the framework now has an answer, and the row says why the site keeps its own.

| Issue | Workaround |
|---|---|
| Werks #166, #167 (fixed) | Precompressed pages and public files stay: brotli q11 is smaller than what Werks does per request |
| Werks #176 (fixed) | Own HTTP/3 service and `altSvc` middleware stay: Wire's `Serve` fails the whole start when the UDP port can't be bound, and here HTTP/3 is never fatal |
| Werks #177 (fixed) | `cmd/prebuild` + `pages` stay: `fw export --ssr` renders one variant of a page, not one per colour mode |
| Werks #183 (fixed) | SSR tests still carry `//go:build !js`: they need server packages |
| Widgets #165 (fixed) | Dark-first modes and prerendered theme variants stay (`WithMode` seeds them) |
| Widgets #169 (fixed) | Score rows stay: visible text is the name, activity via `aria-describedby` |
| Wire #186 (fixed) | Own access log stays, Wire's record filtered by `quietWire`: Wire logs every request at one level, and here 5xx are errors and healthy probes debug |
| Werks #159 | `head.Link` has no `crossorigin`, so `ui/chat_wasm.go` adds the chat's manifest link itself |
| Werks #197 (fixed) | goldmark for Markdown stays: posts have picture, video, code and chart blocks of their own |
| Werks #201 (fixed) | `ui.AdminSession` stays: it also redirects signed-out visitors and marks the pages `no-store` and `noindex` |
| Werks #273 (fixed) | Removed `ui/load_wasm.go` / `ui/load_server.go` (`detachLoad`): `router/navigate.go` now detaches `router.Loaded` loader contexts natively |
| Werks #279 (partially fixed), #289 | `Cache-Control: no-store` is now preserved by `app.Handler`; `lockPrivateHeaders` in `ui/blog_server.go` still keeps `Referrer-Policy: no-referrer` because `applyContentPolicyHeaders` unconditionally sets `strict-origin-when-cross-origin` |
| Werks #280 (fixed) | `ui/admin.go` uses `rc.SetQueries` for atomic multi-param URL updates |
| Werks #282 (fixed) | `ui/style.go` uses `css.DeclsFallback` to keep the `100vh`/`100dvh` fallback pair on `shellStyle` |
| Werks #283 (fixed) | `ui/blog_style.go` uses the new typed CSS helpers (`MinInlineSize`, `PaddingBlockStart`, `BorderBlockEnd`, `FontVariantNumeric`, etc.) |
| Werks #287 (fixed) | `rpc.StreamDef.Subscribe` now auto-reconnects on `js/wasm` with `Last-Event-ID` and `online` wakeup. `ui/chat.go` (`watch`) and `ui/chat_live.go` (`listen`) pass `rpc.SingleAttempt()` because their server streams replay from top / live pub-sub without `LastEventID` cursors |
| Werks #290 | `css.Decls` doesn't know `font-synthesis-weight`, so `ui/workspace_style.go` uses `font-synthesis: style` |
| Werks #291 | `rc.Navigate` in an event handler hangs the tab when the target page has a loader. `goPage` in `ui/workspace_header.go` calls it on a goroutine |
| Werks #294 | `css.Decls` doesn't know `-webkit-box-decoration-break`, which Safari needs. `watchCloneOld` in `ui/watch_style.go` uses `css.RawDecl`, and `TestEveryStyleBuilds` builds every style once, because such a panic otherwise waits until the style is first used |
| Widgets #347 | `widgets.CommandPalette` without a trigger leaves an empty line in the flow. `wsOverlays` in `ui/workspace_style.go` holds the palette and the drawer out of it |
| Widgets #348 | `charts.RangeBand` has no categorical axis. `jobsVariants` in `ui/jobs_metrics.go` gives each résumé version a short series of its own, and leaves the names to the legend |
| Widgets #349 | `widgets.Table` warns in development that `Rows` is nil when `RowsFn` is set. `jobsRows` in `ui/jobs_metrics.go` passes a signal as `Rows` |
| Widgets #350 | `widgets.Tabs` without `KeepMounted` fades the open panel in again at hydration. `JobsListPage` in `ui/jobs_list.go` keeps its panels mounted |
| Widgets #351 | A sortable heading in a ruled `widgets.Table` is larger than its neighbours. A rule in `watchGlobals` (`ui/watch_style.go`) lets it inherit their size |
| Widgets #352 | `kit.Button` keeps its `AriaLabel` while it shows its `ConfirmLabel`. `button` in `ui/watch_admin.go` puts the row's name in `title` on buttons that ask first |
| Widgets (not filed yet) | Two faults the site has no workaround for. An empty `widgets.Table` puts `role="status"` on its one cell, so axe reports the row (`aria-required-children`): seen at `/admin/security` with no tokens or sign-ins. A table that pages names its `Pagination` landmark only "Pagination", so two of them on a page share a name (`landmark-unique`) |
| Widgets #260 (fixed) | Removed the dialog row-limit global rule from `ui/chat_style.go`: `widgets.Dialog` now sets `grid-template-rows: minmax(0, 1fr)` natively |
| Widgets #261 (fixed) | `widgets.Menu` now closes parent menus on child selection; `kids` in `ui/chat_pop.go` remains only to keep checked/radio submenu rows open |
| Widgets #325, #345 | `kit.Segmented` `optionContent` now wraps the row in flex, keeping the glyph alignment/tone rule in `ui/blog_style.go` for the inner `span[aria-hidden="true"]` and `--st` colour |
| Widgets #329 (fixed) | `ui/home.go` and `ui/encores.go` use `kit.ButtonOpts.External: true` instead of manual `Target`/`aria-describedby`/`sr-only` spans |
| Widgets #330 (fixed) | `extTextLink` in `ui/home.go` and the `AGENTS.md` quote link use `kit.Link` with `External: true`, `NoMark: true`, and `Trailing: cue("external")` |
| Widgets #334 (fixed) | Removed the `btnSlot` workaround in `ui/blog_style.go`: `kit.Button` now wraps `Leading` and `Trailing` in `btnSlot` |
| Widgets #336 (fixed) | Removed duplicate `::-webkit-search-cancel-button` rules from `ui/blog_style.go` and `ui/chat_style.go`: `ds.Globals` now hides it when `Clearable: true` |
| Widgets #340 (fixed) | Removed the `iconBtn` font-size override in `ui/chat_style.go`: `kit.Button` now uses `var(--c-text)` |
| Widgets #341 (fixed) | `shareMenu` in `ui/chat_pop.go` uses `widgets.PopoverOpts.Leading` directly instead of a custom `Trigger` wrapper |
| Widgets #343 (fixed) | Chat composer, search, and rules controls use `kit.TextFieldOpts.HideLabel`/`Plain` and `kit.SelectOpts.HideLabel`, replacing manual CSS hacks in `ui/chat_style.go` |
| Werks #223 (fixed) | The chat still gives a bare `h.Key` an element of its own (`h.Div(h.Key(…))`). New code needn't |
| Widgets #175 (fixed) | `codeBlock` stays: `widgets.CodeBlock` looks different, and its tokens are not the site's |
| Widgets #176 (fixed) | The video player and click-to-load embed in `ui/blog_blocks.go` stay: `widgets.Embed` looks different |
| Widgets #154 (fixed) | Between the fold and 72rem the menu stays a step smaller (`navTight`, `navTightest`), so that it is one row there and not a Menu button |
| Werks #213 (fixed) | `ui/longlist.go` stays for now; `virtual.List` with `Measure` and `StickToEnd` could take its place |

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
| Widgets #260 | A rule in `ui/chat_style.go` gives the layer around a dialog `grid-template-rows: minmax(0, 1fr)`; without it a dialog taller than the window can't be scrolled |
| Widgets #261 | Entries of nested menus go through `kids` (`ui/chat_pop.go`), which closes the menu around them |
| Werks #223 (fixed) | The chat still gives a bare `h.Key` an element of its own (`h.Div(h.Key(…))`). New code needn't |
| Widgets #175 (fixed) | `codeBlock` stays: `widgets.CodeBlock` looks different, and its tokens are not the site's |
| Widgets #176 (fixed) | The video player and click-to-load embed in `ui/blog_blocks.go` stay: `widgets.Embed` looks different |
| Widgets #154 (fixed) | Between the fold and 72rem the menu stays a step smaller (`navTight`, `navTightest`), so that it is one row there and not a Menu button |
| Werks #213 (fixed) | `ui/longlist.go` stays for now; `virtual.List` with `Measure` and `StickToEnd` could take its place |

# Site structure

The services page, the two client bundles, and how addresses carry state.

## Services page

- `/services` and `/es/services` (`ui/services.go`), titled Commissions / Encargos: custom software and websites. The live-app menu is called Live apps / Apps so the two don't clash.
- **The home page links to it from the menu only.** The home page is about Earl's work as an engineer, so it has no section, button or footer for commissions.
- **No invented claims.** No prices, clients, testimonials, turnaround times or availability unless Earl supplies them. Each kind of software points at a real, finished project, never an experiment. MailCraft++ leads as the example of a professional tool tuned to one company; keep its credit to MailCraft (UCSLabs).
- **The brief** never touches the server. The answers build a `mailto:` address (CRLF breaks, `%20` for spaces) and a copyable text; `sv.b.long` warns past `longMailto`, where mail programs start cutting. Without the client the button still opens an email with the questions in it.

## Two bundles

- Production ships two Wasm programs so the private pages don't slow the public ones: `cmd/client` (`ui.NewPublicApp`, `fw.json`, `dist/`) and `cmd/private` (`ui.NewPrivateApp`, `fw.private.json`, `dist-private/`). `cmd/server/apps.go` sends each path its own. Development uses one program with everything (`ui.NewApp`).
- A link between the two is a full page load; `newApp` in `ui/app.go` handles it.
- **To add a private page:** put its route in `privateRoutes` and its path in `PrivatePath` (`ui/app.go`), its prefix in the `AdminSession` check (`ui/blog_server.go`) and in `isLivePath` (`cmd/server/main.go`), and start every one of its procedures with the `sessionOf(ctx).ok` check. Add it to `TestChatIsPrivate`.

## URL state

- The colour mode lives in `?mode=light|dark` (none means the visitor hasn't chosen; dark is the default). The server renders from it ahead of the cookie (`pages.RequestMode`), the toggle writes it through the router (`SetQuery`), and `router.StickyQuery` carries it across client navigations. Never change the address behind the router's back: links would carry the old mode.
- **Navigate only once the page is mounted** (`h.OnMount`). On the first page an `rx.Effect` made while rendering runs at once, before the router has committed the page; navigating there, even just the query, builds the page again and moves focus to it, and with a loader it never ends.
- The language lives in the path (`/es/...`), one URL per language for search engines. `?lang=es|en` redirects to that path, keeping other parameters (`langParam`, in front of everything).

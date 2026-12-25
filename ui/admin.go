package ui

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// The editor: sign-in, first-run setup, the list of posts and the editor
// itself. Only Earl uses it, so it is English only. The server keeps it out
// of caches and search engines and sends signed-out visitors to the sign-in
// page (AdminSession); every procedure checks the session again.

func adminRoutes(mux *router.Mux) {
	// detachLoad works around GoWebFrameWerks#273 on js/wasm.
	mux.Handle("/admin/login", AdminLoginPage)
	mux.Handle("/admin/setup", router.Loaded(detachLoad(loadSetup), AdminSetupPage))
	mux.Handle("/admin/posts", router.Loaded(detachLoad(loadAdminPosts), AdminPostsPage))
	mux.Handle("/admin/posts/{id}", router.Loaded(detachLoad(loadEditor), AdminEditorPage))
}

// adminPage is the site's shell around an editor page, out of the index.
func adminPage(ctx context.Context, title string, body ...slot) h.Node {
	m := pageMeta{Path: "/blog", Title: title + ", editor", Extra: []h.Item{head.Robots("noindex, nofollow")}}
	return page(ctx, m, body...)
}

// adminHead is an editor page's heading row.
func adminHead(ctx context.Context, title string, actions ...slot) h.Node {
	return h.Header(adminTop.Sheet(),
		h.Div(h.P(heroRole.Sheet(), signature(ctx), h.Span(h.T("Editor"))),
			h.H1(adminTitle.Sheet(), h.T(title))),
		row(ctx, actions...))
}

// problem is an error message in a live region, shown while msg is set.
func problem(msg *rx.Signal[string]) h.Node {
	return h.Div(h.Attr("role", "alert"), h.If(func(t *rx.Track) bool { return msg.Get(t) != "" }, func(ctx context.Context) h.Node {
		return widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Text: kit.Fn(msg.Get)})
	}))
}

// safeNext is where to go after signing in: an editor page, never elsewhere.
func safeNext(next string) string {
	if (strings.HasPrefix(next, "/admin/") || next == "/chat" || strings.HasPrefix(next, "/chat/") || strings.HasPrefix(next, "/canvas/")) && !strings.HasPrefix(next, "/admin/login") && !strings.ContainsAny(next, "\\") && !strings.HasPrefix(next, "//") {
		return next
	}
	return "/admin/posts"
}

// AdminLoginPage asks for the password and the authenticator's code.
func AdminLoginPage(ctx context.Context, rc *router.Context) h.Node {
	password, code := rx.New(""), rx.New("")
	busy, failed := rx.New(false), rx.New("")
	submit := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		failed.Set("")
		app.Go(ctx, func(ctx context.Context) {
			_, err := AdminSignIn.Call(ctx, SignInIn{Password: password.Peek(), Code: strings.ReplaceAll(code.Peek(), " ", "")})
			busy.Set(false)
			if err != nil {
				failed.Set(messageOf(err))
				code.Set("")
				return
			}
			password.Set("")
			rememberOwner()
			next := safeNext(rc.PeekQuery("next"))
			if strings.HasPrefix(next, "/canvas/") {
				loadPage(next) // not a page of the client's
				return
			}
			rc.Navigate(next, router.WithReplace())
		})
	}
	return adminPage(ctx, "Sign in", func(ctx context.Context) h.Node {
		return h.Section(adminNarrow.Sheet(), h.Attr("aria-labelledby", "login-title"),
			h.Header(h.P(heroRole.Sheet(), signature(ctx), h.Span(h.T("Editor"))), h.H1(adminTitle.Sheet(), h.ID("login-title"), h.T("Sign in"))),
			h.Form(adminForm.Sheet(), h.FormSubmit(busy.Get, submit), accountName(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Password"), Name: "password", Kind: kit.KindPassword, Revealable: true, Required: true, Autocomplete: "current-password", Value: password}),
				codeField(ctx, code, "Code from your authenticator app"),
				problem(failed),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign in"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit("Signing in…"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}}),
			),
			devLoginSection(ctx, rc, busy, failed),
		)
	})
}

// codeField is the six-digit one-time code.
func codeField(ctx context.Context, code *rx.Signal[string], label string) h.Node {
	return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), Name: "code", Required: true, InputMode: "numeric", Autocomplete: "one-time-code",
		Pattern: "[0-9 ]{6,7}", NoSpellcheck: true, Value: code, Common: kit.Common{Description: kit.Lit("Six digits. A new code appears every 30 seconds.")}})
}

type setupData struct {
	Token string   `json:"token"`
	Key   SetupKey `json:"key"`
	Bad   string   `json:"bad,omitempty"`
}

func loadSetup(ctx context.Context, rc *router.Context) (setupData, error) {
	tok := rc.PeekQuery("token")
	k, err := AdminSetupKey.Call(ctx, tok)
	if err != nil {
		return setupData{Bad: messageOf(err)}, nil
	}
	return setupData{Token: tok, Key: k}, nil
}

// AdminSetupPage sets the password and pairs an authenticator app, once,
// with the link the server logs at its first start.
func AdminSetupPage(ctx context.Context, rc *router.Context, data rx.Read[setupData]) h.Node {
	d := data.Peek()
	if d.Bad != "" {
		return adminPage(ctx, "Set up", func(ctx context.Context) h.Node {
			return h.Section(adminNarrow.Sheet(), adminHead(ctx, "Set up the editor"),
				widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Lit(d.Bad)}),
				h.P(router.Link("/admin/login", tagLink.Sheet(), h.T("Go to sign-in"))))
		})
	}
	password, confirm, code := rx.New(""), rx.New(""), rx.New("")
	busy, failed := rx.New(false), rx.New("")
	fields := rx.NewEqual(map[string]string{}, func(a, b map[string]string) bool { return false })
	submit := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		failed.Set("")
		app.Go(ctx, func(ctx context.Context) {
			_, err := AdminSetup.Call(ctx, SetupIn{Token: d.Token, Password: password.Peek(), Confirm: confirm.Peek(), Code: strings.ReplaceAll(code.Peek(), " ", "")})
			busy.Set(false)
			if err != nil {
				failed.Set(messageOf(err))
				fields.Set(fieldsOf(err))
				return
			}
			rememberOwner()
			rc.Navigate("/admin/posts", router.WithReplace())
		})
	}
	fieldErr := func(name string) (rx.Getter[bool], kit.Text) {
		return func(t *rx.Track) bool { return fields.Get(t)[name] != "" },
			kit.Fn(func(t *rx.Track) string { return fields.Get(t)[name] })
	}
	pwBad, pwErr := fieldErr("password")
	cfBad, cfErr := fieldErr("confirm")
	cdBad, cdErr := fieldErr("code")
	return adminPage(ctx, "Set up", func(ctx context.Context) h.Node {
		return h.Section(adminNarrow.Sheet(), h.Attr("aria-labelledby", "setup-title"),
			h.Header(h.P(heroRole.Sheet(), signature(ctx), h.Span(h.T("Editor"))), h.H1(adminTitle.Sheet(), h.ID("setup-title"), h.T("Set up the editor"))),
			h.Form(adminForm.Sheet(), h.FormSubmit(busy.Get, submit),
				h.Fieldset(adminSet.Sheet(), h.Legend(adminLegend.Sheet(), h.T("1. Choose a password")), accountName(),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Password"), Name: "password", Kind: kit.KindPassword, Revealable: true, Required: true, MinLength: 12,
						Autocomplete: "new-password", Value: password, Invalid: pwBad, Error: pwErr, Common: kit.Common{Description: kit.Lit("At least 12 characters. A long phrase is easiest.")}}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Password again"), Name: "confirm", Kind: kit.KindPassword, Required: true, Autocomplete: "new-password", Value: confirm, Invalid: cfBad, Error: cfErr}),
				),
				h.Fieldset(adminSet.Sheet(), h.Legend(adminLegend.Sheet(), h.T("2. Add the editor to an authenticator app")),
					h.P(h.T("Scan the code with an app such as 1Password, Google Authenticator or Authy, or type the key into it.")),
					h.Div(qrRow.Sheet(),
						h.Svg(qrBox.Sheet(), h.Attr("viewBox", "0 0 "+strconv.Itoa(d.Key.Size)+" "+strconv.Itoa(d.Key.Size)), h.Attr("role", "img"),
							h.Attr("aria-label", "QR code for the authenticator app"), h.Attr("shape-rendering", "crispEdges"),
							h.Elem("rect", h.Attr("width", "100%"), h.Attr("height", "100%"), h.Attr("fill", "#fff")),
							h.Path(h.Attr("d", d.Key.QR), h.Attr("fill", "#000"))),
						h.Div(h.P(meta.Sheet(), h.T("Key")), h.P(keyText.Sheet(), h.T(d.Key.Key))),
					),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Code the app shows"), Name: "code", Required: true, InputMode: "numeric", Autocomplete: "one-time-code",
						Pattern: "[0-9 ]{6,7}", NoSpellcheck: true, Value: code, Invalid: cdBad, Error: cdErr}),
				),
				problem(failed),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Finish setup"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit("Setting up…"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}}),
			),
		)
	})
}

// fieldsOf is the per-field messages of a validation error.
func fieldsOf(err error) map[string]string {
	var se *rpc.StatusError
	if asStatus(err, &se) && se.Fields != nil {
		return se.Fields
	}
	return map[string]string{}
}

func loadAdminPosts(ctx context.Context, _ *router.Context) ([]AdminPost, error) {
	return AdminPosts.Call(ctx, struct{}{})
}

// postState is a post's status in words.
func postState(p AdminPost) string {
	switch {
	case p.Draft():
		return "Draft"
	case postDate(p.Published).After(time.Now()):
		return "Scheduled"
	}
	return "Published"
}

// signOut ends the session and goes to the sign-in page.
func signOut(ctx context.Context) slot {
	return func(ctx context.Context) h.Node {
		rc := router.From(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign out"), Leading: cue("logout"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeMd, Attrs: []h.Item{h.Data("ec", "act-signout")}}, OnClick: func() {
			app.Go(ctx, func(ctx context.Context) {
				_, _ = AdminSignOut.Call(ctx, struct{}{})
				forgetOwner()
				forgetLocal(draftKey)
				forgetLocal(notesKey)
				if rc != nil {
					rc.Navigate("/admin/login", router.WithReplace())
				}
			})
		}})
	}
}

// postSortTime returns the RFC 3339 timestamp shown and sorted in the table.
func postSortTime(p AdminPost) string {
	if !p.Draft() {
		return p.Published
	}
	return p.Updated
}

func postMatchesQuery(p AdminPost, q string) bool {
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(p.Title), q) ||
		strings.Contains(strings.ToLower(p.Slug), q) ||
		strings.Contains("/blog/"+strings.ToLower(p.Slug), q) {
		return true
	}
	for _, tag := range p.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

func comparePostTitle(a, b AdminPost) int {
	return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
}

func comparePostStatus(a, b AdminPost) int {
	return strings.Compare(postState(a), postState(b))
}

func comparePostSlug(a, b AdminPost) int {
	return strings.Compare(strings.ToLower(a.Slug), strings.ToLower(b.Slug))
}

func comparePostDate(a, b AdminPost) int {
	return postDate(postSortTime(a)).Compare(postDate(postSortTime(b)))
}

func sortAdminPosts(rows []AdminPost, st widgets.TableSortState) []AdminPost {
	if st.Column == "" {
		return rows
	}
	var cmp func(a, b AdminPost) int
	switch st.Column {
	case "title":
		cmp = comparePostTitle
	case "status":
		cmp = comparePostStatus
	case "slug":
		cmp = comparePostSlug
	case "date":
		cmp = comparePostDate
	default:
		return rows
	}
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b AdminPost) int {
		n := cmp(a, b)
		if st.Descending {
			return -n
		}
		return n
	})
	return out
}

func adminPostCountLabel(shownStart, shownEnd, matched, total int, filtered bool) string {
	unit := "posts"
	if matched == 1 {
		unit = "post"
	}
	if matched == 0 {
		if filtered {
			return "Showing 0 matching posts (" + strconv.Itoa(total) + " total)"
		}
		return "Showing 0 posts"
	}
	label := "Showing " + strconv.Itoa(shownStart) + "–" + strconv.Itoa(shownEnd) + " of " + strconv.Itoa(matched) + " " + unit
	if filtered && matched != total {
		label += " (" + strconv.Itoa(total) + " total)"
	}
	return label
}

func tagTone(tag string) string {
	var sum uint32
	for i := 0; i < len(tag); i++ {
		sum = sum*31 + uint32(tag[i])
	}
	return strconv.Itoa(int(sum % 4))
}

func postStateTone(state string) widgets.Tone {
	switch state {
	case "Published":
		return widgets.ToneSuccess
	case "Scheduled":
		return widgets.ToneWarning
	default:
		return widgets.ToneNeutral
	}
}

type adminPostsState struct {
	query    string
	status   string
	pageSize int
	page     int
	sort     widgets.TableSortState
}

func parseAdminPostsQuery(rc *router.Context) adminPostsState {
	st := adminPostsState{
		status:   "all",
		pageSize: 10,
		page:     1,
		sort:     widgets.TableSortState{Column: "date", Descending: true},
	}
	if rc == nil {
		return st
	}
	st.query = rc.PeekQuery("q")
	switch strings.ToLower(strings.TrimSpace(rc.PeekQuery("status"))) {
	case "published", "draft", "scheduled":
		st.status = strings.ToLower(strings.TrimSpace(rc.PeekQuery("status")))
	}
	switch rc.PeekQuery("size") {
	case "5", "10", "25", "50":
		if n, err := strconv.Atoi(rc.PeekQuery("size")); err == nil {
			st.pageSize = n
		}
	}
	if n, err := strconv.Atoi(rc.PeekQuery("page")); err == nil && n >= 1 {
		st.page = n
	}
	switch col := strings.ToLower(strings.TrimSpace(rc.PeekQuery("sort"))); col {
	case "title", "status", "slug", "date":
		st.sort.Column = col
		dir := strings.ToLower(strings.TrimSpace(rc.PeekQuery("dir")))
		if dir == "asc" {
			st.sort.Descending = false
		} else if dir == "desc" {
			st.sort.Descending = true
		} else {
			st.sort.Descending = col == "date"
		}
	}
	return st
}

func sameURLValues(a, b url.Values) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		if !slices.Equal(av, b[k]) {
			return false
		}
	}
	return true
}

func applyAdminPostsQuery(raw string, st adminPostsState) (next string, changed bool) {
	cur, err := url.ParseQuery(raw)
	if err != nil {
		cur = url.Values{}
	}
	vals, _ := url.ParseQuery(raw)
	if vals == nil {
		vals = url.Values{}
	}
	if q := strings.TrimSpace(st.query); q != "" {
		vals.Set("q", q)
	} else {
		vals.Del("q")
	}
	if st.status != "" && st.status != "all" {
		vals.Set("status", st.status)
	} else {
		vals.Del("status")
	}
	if st.pageSize != 10 && (st.pageSize == 5 || st.pageSize == 25 || st.pageSize == 50) {
		vals.Set("size", strconv.Itoa(st.pageSize))
	} else {
		vals.Del("size")
	}
	if st.page > 1 {
		vals.Set("page", strconv.Itoa(st.page))
	} else {
		vals.Del("page")
	}
	if st.sort.Column != "" && !(st.sort.Column == "date" && st.sort.Descending) {
		vals.Set("sort", st.sort.Column)
		if st.sort.Descending {
			vals.Set("dir", "desc")
		} else {
			vals.Set("dir", "asc")
		}
	} else {
		vals.Del("sort")
		vals.Del("dir")
	}
	if sameURLValues(cur, vals) {
		return raw, false
	}
	return vals.Encode(), true
}

func filterAdminPosts(posts []AdminPost, q, status string) []AdminPost {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []AdminPost
	for _, p := range posts {
		if status != "all" && strings.ToLower(postState(p)) != status {
			continue
		}
		if !postMatchesQuery(p, q) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// AdminPostsPage lists every post, drafts included, in a paginated admin table.
func AdminPostsPage(ctx context.Context, rc *router.Context, data rx.Read[[]AdminPost]) h.Node {
	posts := data.Peek()
	initState := parseAdminPostsQuery(rc)
	return adminPage(ctx, "Posts", func(ctx context.Context) h.Node {
		var body h.Node
		if len(posts) == 0 {
			body = widgets.EmptyState(ctx, widgets.EmptyOpts{
				Bordered:     true,
				Compact:      true,
				HeadingLevel: 2,
				Title:        kit.Lit("No posts yet"),
				Text:         kit.Lit("Start your first post with New post."),
			})
		} else {
			searchInput := rx.New(initState.query)
			query := rx.New(initState.query)
			status := rx.New(initState.status)
			pageSizeStr := rx.New(strconv.Itoa(initState.pageSize))
			initMatched := sortAdminPosts(filterAdminPosts(posts, initState.query, initState.status), initState.sort)
			initPages := 1
			if len(initMatched) > 0 {
				initPages = (len(initMatched) + initState.pageSize - 1) / initState.pageSize
			}
			initPage := min(max(initState.page, 1), initPages)
			page := rx.New(initPage)
			sortState := rx.New(initState.sort)

			isFiltered := func(t *rx.Track) bool {
				return strings.TrimSpace(query.Get(t)) != "" || status.Get(t) != "all"
			}
			pageSize := rx.NewMemo(ctx, func(t *rx.Track) int {
				n, err := strconv.Atoi(pageSizeStr.Get(t))
				if err != nil || n < 1 {
					return 10
				}
				return n
			})
			matched := rx.NewMemoEqual(ctx, func(a, b []AdminPost) bool { return false }, func(t *rx.Track) []AdminPost {
				return sortAdminPosts(filterAdminPosts(posts, query.Get(t), status.Get(t)), sortState.Get(t))
			})
			totalPages := rx.NewMemo(ctx, func(t *rx.Track) int {
				n := len(matched.Get(t))
				ps := pageSize.Get(t)
				if n == 0 {
					return 1
				}
				return (n + ps - 1) / ps
			})
			sliceFor := func(all []AdminPost, cur, ps int) []AdminPost {
				if len(all) == 0 {
					return nil
				}
				pages := max(1, (len(all)+ps-1)/ps)
				cur = min(max(cur, 1), pages)
				start := (cur - 1) * ps
				end := min(start+ps, len(all))
				return slices.Clone(all[start:end])
			}
			// Bind table rows directly to a pure memo (no WatchSync mirror signal).
			pageRows := rx.NewMemoEqual(ctx, func(a, b []AdminPost) bool { return false }, func(t *rx.Track) []AdminPost {
				all := matched.Get(t)
				ps := pageSize.Get(t)
				pages := totalPages.Get(t)
				clamped := min(max(page.Get(t), 1), pages)
				return sliceFor(all, clamped, ps)
			})
			// Sync table state to URL query params only after mount so SSR never
			// navigates and the first client render cannot loop (see ui/mode.go).
			syncURLMount := h.OnMount(func(mountCtx context.Context, _ *h.ElRef) {
				if rc == nil {
					return
				}
				rx.Effect(mountCtx, func(_ context.Context, t *rx.Track) {
					pages := totalPages.Get(t)
					curPage := min(max(page.Get(t), 1), pages)
					st := adminPostsState{
						query:    query.Get(t),
						status:   status.Get(t),
						pageSize: pageSize.Get(t),
						page:     curPage,
						sort:     sortState.Get(t),
					}
					loc := rc.Location(rx.Untracked())
					nextQuery, changed := applyAdminPostsQuery(loc.RawQuery, st)
					if !changed {
						return
					}
					target := loc.Path
					if nextQuery != "" {
						target += "?" + nextQuery
					}
					if loc.Hash != "" {
						target += "#" + loc.Hash
					}
					rc.Navigate(target, router.WithReplace(), router.WithScroll(false))
				})
			})

			resetPage := func() { page.Set(1) }
			applySearch := func(v string) {
				if query.Peek() == v {
					return
				}
				rx.Batch(ctx, func() {
					query.Set(v)
					page.Set(1)
				})
			}
			searchDebounce := rx.NewDebouncer(ctx, 250*time.Millisecond, func() {
				applySearch(searchInput.Peek())
			})
			clearFilters := func() {
				searchDebounce.Cancel()
				rx.Batch(ctx, func() {
					searchInput.Set("")
					query.Set("")
					status.Set("all")
					page.Set(1)
				})
			}

			toggleSort := func(col string) {
				cur := sortState.Peek()
				var next widgets.TableSortState
				switch {
				case cur.Column != col:
					next = widgets.TableSortState{Column: col, Descending: false}
				case !cur.Descending:
					next = widgets.TableSortState{Column: col, Descending: true}
				default:
					next = widgets.TableSortState{}
				}
				rx.Batch(ctx, func() {
					sortState.Set(next)
					page.Set(1)
				})
			}

			thLabel := func(ctx context.Context, icon glyph.Name, text, tone string) h.Node {
				return h.Span(adminThLabel.Sheet(), h.Data("th-tone", tone),
					h.Span(adminGlyphSlot.Sheet(), h.Aria("hidden", "true"), cue(icon)(ctx)),
					h.Span(h.T(text)))
			}
			sortHeader := func(ctx context.Context, id, text string, icon glyph.Name, tone string, end bool) h.Node {
				thItems := []h.Item{adminTh.Sheet(), h.Attr("scope", "col"), h.BindAttr("aria-sort", func(t *rx.Track) string {
					st := sortState.Get(t)
					if st.Column != id {
						return ""
					}
					if st.Descending {
						return "descending"
					}
					return "ascending"
				})}
				if end {
					thItems = append(thItems, adminThEnd.Sheet())
				}
				btn := h.Button(adminSortBtn.Sheet(), h.Type("button"), h.Click(func() { toggleSort(id) }),
					h.Span(adminGlyphSlot.Sheet(), h.Data("th-tone", tone), h.Aria("hidden", "true"), cue(icon)(ctx)),
					h.Span(h.T(text)),
					h.Span(adminSortMark.Sheet(), h.Data("ec", "sort-mark"), h.Aria("hidden", "true"), h.Text(func(t *rx.Track) string {
						if sortState.Get(t).Column != id {
							return "\u2195"
						}
						return "\u2191"
					})))
				return h.Th(append(thItems, btn)...)
			}
			staticHeader := func(ctx context.Context, text string, icon glyph.Name, tone string, end bool) h.Node {
				thItems := []h.Item{adminTh.Sheet(), h.Attr("scope", "col")}
				if end {
					thItems = append(thItems, adminThEnd.Sheet())
				}
				return h.Th(append(thItems, thLabel(ctx, icon, text, tone))...)
			}

			toolbar := h.Div(adminToolbar.Sheet(),
				h.Div(adminSearchBox.Sheet(),
					kit.TextField(ctx, kit.TextFieldOpts{
						Label:       kit.Lit("Search"),
						Kind:        kit.KindSearch,
						Placeholder: kit.Lit("Title, slug, or tag…"),
						Clearable:   true,
						Value:       searchInput,
						OnInput: func(v string) {
							if strings.TrimSpace(v) == "" {
								searchDebounce.Cancel()
								applySearch("")
								return
							}
							searchDebounce.Trigger()
						},
						OnChange: func(v string) {
							searchDebounce.Cancel()
							applySearch(v)
						},
						Common: kit.Common{Size: kit.SizeSm},
					})),
				kit.Segmented(ctx, kit.SegmentedOpts{
					Label: kit.Lit("Filter by status"),
					Value: status,
					Wrap:  true, Joined: true,
					Options: []kit.Option{
						{Value: "all", Label: kit.Lit("All"), Leading: cue("file"), Attrs: []h.Item{h.Data("status", "all")}},
						{Value: "published", Label: kit.Lit("Published"), Leading: cue("check-circle"), Attrs: []h.Item{h.Data("status", "published")}},
						{Value: "draft", Label: kit.Lit("Draft"), Leading: cue("edit"), Attrs: []h.Item{h.Data("status", "draft")}},
						{Value: "scheduled", Label: kit.Lit("Scheduled"), Leading: cue("clock"), Attrs: []h.Item{h.Data("status", "scheduled")}},
					},
					OnChange: func(string) { resetPage() },
					Common:   kit.Common{Size: kit.SizeSm, Motion: kit.Motion{Preset: kit.MotionNone}},
				}),
				h.Div(adminSizeBox.Sheet(),
					kit.Select(ctx, kit.SelectOpts{
						Label: kit.Lit("Rows per page"),
						Value: pageSizeStr,
						Options: []kit.Option{
							{Value: "5", Label: kit.Lit("5")},
							{Value: "10", Label: kit.Lit("10")},
							{Value: "25", Label: kit.Lit("25")},
							{Value: "50", Label: kit.Lit("50")},
						},
						OnChange: func(string) { resetPage() },
						Common:   kit.Common{Size: kit.SizeSm},
					})),
			)

			metaBar := h.Div(adminMetaBar.Sheet(),
				h.P(adminCount.Sheet(), h.Role("status"), h.Attr("aria-live", "polite"), h.Text(func(t *rx.Track) string {
					n := len(matched.Get(t))
					if n == 0 {
						return adminPostCountLabel(0, 0, 0, len(posts), isFiltered(t))
					}
					ps := pageSize.Get(t)
					cur := min(max(page.Get(t), 1), totalPages.Get(t))
					start := (cur-1)*ps + 1
					end := min(start+ps-1, n)
					return adminPostCountLabel(start, end, n, len(posts), isFiltered(t))
				})),
				h.If(isFiltered, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{
						Label:   kit.Lit("Clear filters"),
						Leading: cue("close"),
						Variant: kit.Ghost,
						OnClick: clearFilters,
						Common:  kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Data("ec", "act-clear")}},
					})
				}),
			)

			table := h.Div(h.Role("region"), h.TabIndex(0), h.Attr("aria-label", "Blog posts"), h.Data("ec", "admin-scroll"),
				h.Table(adminTableEl.Sheet(),
					h.Thead(h.Tr(
						sortHeader(ctx, "title", "Title", "file", "cobalt", false),
						sortHeader(ctx, "status", "Status", "live", "emerald", false),
						sortHeader(ctx, "slug", "Slug", "link", "cobalt", false),
						staticHeader(ctx, "Tags", "tag", "amber", false),
						sortHeader(ctx, "date", "Date", "calendar", "red", true),
						staticHeader(ctx, "Actions", "sliders", "soft", true),
					)),
					h.Tbody(
						h.If(func(t *rx.Track) bool { return len(matched.Get(t)) == 0 }, func(context.Context) h.Node {
							return h.Tr(h.Td(adminTdEmpty.Sheet(), h.Attr("colspan", "6"), h.Role("status"),
								h.T("No matching posts. Clear your search or status filter to see all posts.")))
						}),
						h.ForSlice(pageRows.Get, func(p AdminPost) string { return strconv.FormatInt(p.ID, 10) }, func(a, b AdminPost) bool {
							return a.ID == b.ID && a.Title == b.Title && a.Slug == b.Slug && a.Published == b.Published && a.Updated == b.Updated && slices.Equal(a.Tags, b.Tags)
						}, func(ctx context.Context, item rx.Read[AdminPost], at rx.Read[int]) h.Node {
							p := item.Peek()
							state := postState(p)
							kind := "Edited"
							when := p.Updated
							if !p.Draft() {
								when = p.Published
								if state == "Scheduled" {
									kind = "Goes live"
								} else {
									kind = "Published"
								}
							}
							var tagsNode h.Node
							if len(p.Tags) == 0 {
								tagsNode = h.Span(adminMutedDash.Sheet(), h.Attr("aria-label", "No tags"), h.T("—"))
							} else {
								chips := []h.Item{adminTagList.Sheet()}
								for _, tag := range p.Tags {
									chips = append(chips, h.Span(adminTagChip.Sheet(), h.Data("tag-tone", tagTone(tag)), h.T(tag)))
								}
								tagsNode = h.Div(chips...)
							}
							editPath := "/admin/posts/" + strconv.FormatInt(p.ID, 10)
							acts := []h.Item{adminActRow.Sheet(),
								kit.Button(ctx, kit.ButtonOpts{
									Label:   kit.Lit("Edit"),
									Href:    editPath,
									Leading: cue("edit"),
									Variant: kit.Secondary,
									Common:  kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Edit " + p.Title), Attrs: []h.Item{h.Data("ec", "row-edit")}},
								}),
							}
							if state == "Published" {
								acts = append(acts, kit.Button(ctx, kit.ButtonOpts{
									Label:   kit.Lit("View"),
									Href:    "/blog/" + p.Slug,
									Leading: cue("eye"),
									Variant: kit.Ghost,
									Common:  kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("View " + p.Title), Attrs: []h.Item{h.Data("ec", "row-view")}},
								}))
							}
							return h.Tr(h.BindAttr("data-stripe", func(t *rx.Track) string {
								if at.Get(t)%2 == 1 {
									return "true"
								}
								return ""
							}),
								h.Th(adminTd.Sheet(), h.Attr("scope", "row"), h.Div(adminPostTitle.Sheet(),
									router.Link(editPath, adminPostLink.Sheet(), h.T(p.Title)))),
								h.Td(adminTd.Sheet(), widgets.Badge(ctx, widgets.BadgeOpts{
									Label:  kit.Lit(state),
									Tone:   postStateTone(state),
									Dot:    true,
									Square: true,
									Common: kit.Common{Size: kit.SizeSm},
								})),
								h.Td(adminTd.Sheet(), h.Code(adminSlugCell.Sheet(), h.T("/blog/"+p.Slug))),
								h.Td(adminTd.Sheet(), tagsNode),
								h.Td(adminTd.Sheet(), adminTdEnd.Sheet(), h.Span(adminDateCell.Sheet(),
									h.Span(adminDateKind.Sheet(), h.T(kind)),
									timeEl(ctx, when))),
								h.Td(adminTd.Sheet(), adminTdEnd.Sheet(), h.Div(acts...)),
							)
						}),
					),
				),
			)

			pager := h.If(func(t *rx.Track) bool { return len(matched.Get(t)) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(adminPagerBar.Sheet(),
					h.P(adminPageInfo.Sheet(), h.Text(func(t *rx.Track) string {
						pages := totalPages.Get(t)
						cur := min(max(page.Get(t), 1), pages)
						return "Page " + strconv.Itoa(cur) + " of " + strconv.Itoa(pages)
					})),
					widgets.Pagination(ctx, widgets.PaginationOpts{
						Common:     kit.Common{Size: kit.SizeSm},
						Label:      kit.Lit("Posts pagination"),
						Page:       page,
						PagesFn:    totalPages.Get,
						SyncBounds: true,
					}),
				)
			})

			body = h.Div(adminTableWrap.Sheet(), syncURLMount, toolbar, metaBar, table, pager)
		}
		return h.Section(adminWide.Sheet(), h.Data("ec", "admin-posts"), h.Attr("aria-labelledby", "posts-title"),
			h.Header(adminTop.Sheet(),
				h.Div(h.P(heroRole.Sheet(), signature(ctx), h.Span(h.T("Editor"))), h.H1(adminTitle.Sheet(), h.ID("posts-title"), h.T("Posts"))),
				row(ctx,
					func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New post"), Href: "/admin/posts/new", Leading: cue("plus"), Common: kit.Common{Size: kit.SizeMd, Attrs: []h.Item{cta.Sheet()}}})
					},
					func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("View the blog"), Href: "/blog", Leading: cue("eye"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeMd, Attrs: []h.Item{h.Data("ec", "act-view")}}})
					},
					signOut(ctx),
				)),
			body)
	})
}

type editorData struct {
	Post    AdminPost       `json:"post"`
	Images  []BlogImage     `json:"images"`
	Videos  []BlogVideoFile `json:"videos"`
	Preview Preview         `json:"preview"`
}

func loadEditor(ctx context.Context, rc *router.Context) (editorData, error) {
	var d editorData
	if id := rc.PeekPathValue("id"); id != "new" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return d, router.ErrRouteNotFound
		}
		if d.Post, err = AdminPostByID.Call(ctx, n); err != nil {
			if statusOf(err) == 404 {
				return d, router.ErrRouteNotFound
			}
			return d, err
		}
	}
	var err error
	if d.Images, err = AdminImages.Call(ctx, struct{}{}); err != nil {
		return d, err
	}
	if d.Videos, err = AdminVideos.Call(ctx, struct{}{}); err != nil {
		return d, err
	}
	if d.Post.Body != "" {
		if d.Preview, err = AdminPreview.Call(ctx, d.Post.Body); err != nil {
			return d, err
		}
	}
	return d, nil
}

// editor is the state of the post being edited.
type editor struct {
	id                     int64
	title, slug, summary   *rx.Signal[string]
	body, cover, published *rx.Signal[string]
	tags                   *rx.Signal[[]string]
	slugTouched            bool
	saved                  *rx.Signal[AdminPost]
	busy                   *rx.Signal[bool]
	failed                 *rx.Signal[string]
	fields                 *rx.Signal[map[string]string]
	preview                *rx.Signal[[]BlogBlock]
	previewN               *rx.Signal[int] // counts preview updates; the preview redraws on each
	pics                   *opener
	picked                 *rx.Signal[[]string] // picture URLs chosen for a gallery, in order
	caret                  *kit.TextSelection   // the cursor in the body, for insert
	entered                bool                 // the writer has been in the body
	words                  *rx.Signal[int]
	images                 *rx.Signal[[]BlogImage]
	videos                 *rx.Signal[[]BlogVideoFile]
	uploading              *rx.Signal[int]
	toast                  *widgets.Toaster
	previewGen             int
	// ctx is the page's: background work starts from it, never from a
	// control's, because a control inside a reactive branch can be torn
	// down while its handler runs, and app.Go skips work whose owner is
	// gone.
	ctx context.Context
}

func newEditor(ctx context.Context, d editorData) *editor {
	p := d.Post
	e := &editor{
		id: p.ID, title: rx.New(p.Title), slug: rx.New(p.Slug), summary: rx.New(p.Summary), body: rx.New(p.Body),
		cover: rx.New(p.Cover), published: rx.New(p.Published),
		tags:        rx.NewEqual(append([]string{}, p.Tags...), equalStrings),
		slugTouched: p.ID != 0,
		saved:       rx.NewEqual(p, func(a, b AdminPost) bool { return false }),
		busy:        rx.New(false), failed: rx.New(""),
		fields:   rx.NewEqual(map[string]string{}, func(a, b map[string]string) bool { return false }),
		preview:  rx.NewEqual(d.Preview.Blocks, func(a, b []BlogBlock) bool { return false }),
		previewN: rx.New(0), pics: newOpener(),
		picked:    rx.NewEqual([]string{}, equalStrings),
		words:     rx.New(d.Preview.Words),
		images:    rx.NewEqual(d.Images, func(a, b []BlogImage) bool { return false }),
		videos:    rx.NewEqual(d.Videos, func(a, b []BlogVideoFile) bool { return false }),
		uploading: rx.New(0),
		toast:     widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}),
		caret:     kit.NewTextSelection(),
		ctx:       ctx,
	}
	return e
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// current is the post as the form has it.
func (e *editor) current(t *rx.Track) AdminPost {
	return AdminPost{ID: e.id, Title: e.title.Get(t), Slug: e.slug.Get(t), Summary: e.summary.Get(t), Body: e.body.Get(t),
		Cover: e.cover.Get(t), Tags: e.tags.Get(t), Published: e.published.Get(t)}
}

// dirty reports unsaved changes.
func (e *editor) dirty(t *rx.Track) bool {
	c, s := e.current(t), e.saved.Get(t)
	return c.Title != s.Title || c.Slug != s.Slug || c.Summary != s.Summary || c.Body != s.Body || c.Cover != s.Cover ||
		c.Published != s.Published || !equalStrings(c.Tags, s.Tags)
}

// save stores the post with the given publish time ("" for a draft) and
// reports how it went.
func (e *editor) save(_ context.Context, published, done string) {
	if e.busy.Peek() {
		return
	}
	e.busy.Set(true)
	e.failed.Set("")
	in := e.current(rx.Untracked())
	in.Published = published
	rc := router.From(e.ctx)
	app.Go(e.ctx, func(ctx context.Context) {
		out, err := AdminSave.Call(ctx, in)
		e.busy.Set(false)
		if err != nil {
			e.failed.Set(messageOf(err))
			e.fields.Set(fieldsOf(err))
			return
		}
		e.fields.Set(map[string]string{})
		created := e.id == 0
		e.id = out.ID
		e.slugTouched = true
		e.slug.Set(out.Slug)
		e.published.Set(out.Published)
		e.tags.Set(append([]string{}, out.Tags...))
		e.saved.Set(e.current(rx.Untracked()))
		e.toast.Show(widgets.Toast{Title: kit.Lit(done), Tone: widgets.ToneSuccess})
		if created && rc != nil {
			// The address now names the post, so a reload finds it.
			rc.Navigate("/admin/posts/"+strconv.FormatInt(out.ID, 10), router.WithReplace(), router.WithScroll(false))
		}
	})
}

// refreshPreview renders the body again a moment after typing stops.
func (e *editor) refreshPreview(_ context.Context) {
	e.previewGen++
	gen := e.previewGen
	app.Go(e.ctx, func(ctx context.Context) {
		time.Sleep(350 * time.Millisecond)
		if gen != e.previewGen {
			return
		}
		p, err := AdminPreview.Call(ctx, e.body.Peek())
		if err != nil || gen != e.previewGen {
			return
		}
		e.preview.Set(p.Blocks)
		e.previewN.Update(func(n int) int { return n + 1 })
		e.words.Set(p.Words)
	})
}

// upload sends dropped or chosen pictures, one after another.
func (e *editor) upload(_ context.Context, files []device.File) {
	for _, f := range files {
		e.uploading.Update(func(n int) int { return n + 1 })
		app.Go(e.ctx, func(ctx context.Context) {
			defer e.uploading.Update(func(n int) int { return n - 1 })
			mf := rpc.MultipartFile{Field: "file", Filename: f.Name, ContentType: f.Type, Size: f.Size, Body: f.Reader()}
			if b, ok := f.JSBlob(); ok {
				mf.Blob = b
			}
			if strings.HasPrefix(f.Type, "video/") {
				v, err := AdminUploadVideo.Call(ctx, mf, nil, nil)
				if err != nil {
					e.toast.Show(widgets.Toast{Title: kit.Lit("Couldn't upload " + f.Name), Text: kit.Lit(messageOf(err)), Tone: widgets.ToneDanger, Duration: -1})
					return
				}
				e.videos.Update(func(list []BlogVideoFile) []BlogVideoFile {
					return append([]BlogVideoFile{v}, slices.DeleteFunc(list, func(o BlogVideoFile) bool { return o.Name == v.Name })...)
				})
				e.toast.Show(widgets.Toast{Title: kit.Lit("Uploaded " + f.Name), Text: kit.Lit("Insert it from Videos."), Tone: widgets.ToneSuccess})
				return
			}
			im, err := AdminUpload.Call(ctx, mf, nil, nil)
			if err != nil {
				e.toast.Show(widgets.Toast{Title: kit.Lit("Couldn't upload " + f.Name), Text: kit.Lit(messageOf(err)), Tone: widgets.ToneDanger, Duration: -1})
				return
			}
			e.images.Update(func(list []BlogImage) []BlogImage { return append([]BlogImage{im}, list...) })
			e.toast.Show(widgets.Toast{Title: kit.Lit("Uploaded " + f.Name), Text: kit.Lit("Insert it from Pictures."), Tone: widgets.ToneSuccess})
		})
	}
}

// insert puts Markdown in the body as a paragraph of its own, below the line
// the cursor is on, or at the end while the writer hasn't been in the text.
// Ctrl+Z takes it out again.
func (e *editor) insert(md, title, text string) {
	body := e.body.Peek()
	at := utf8.RuneCountInString(body)
	if e.entered {
		_, at = e.caret.Range()
	}
	at, lead, tail := blockGap(body, at)
	e.caret.SetRange(at, at)
	e.caret.Insert(lead + md + tail)
	e.toast.Show(widgets.Toast{Title: kit.Lit(title), Text: kit.Lit(text)})
}

// blockGap is where a block goes in body when the cursor is at rune at: the
// end of that line, with the line breaks that keep it a paragraph apart from
// what is before and after.
func blockGap(body string, at int) (end int, lead, tail string) {
	r := []rune(body)
	for end = min(at, len(r)); end < len(r) && r[end] != '\n'; end++ {
	}
	before, after := string(r[:end]), string(r[end:])
	if t := strings.TrimRight(before, "\n"); t != "" {
		lead = strings.Repeat("\n", max(0, 2-(len(before)-len(t))))
	}
	want := 1
	t := strings.TrimLeft(after, "\n")
	if t != "" {
		want = 2
	}
	return end, lead, strings.Repeat("\n", max(0, want-(len(after)-len(t))))
}

// pictureMD is one picture in Markdown, its description to be written.
func pictureMD(im BlogImage) string {
	alt := im.Alt
	if alt == "" {
		alt = "Describe the picture"
	}
	return "![" + alt + "](" + im.URL + ")"
}

const captionTip = ` For a caption, add it in quotes after the address: (… "Like this").`

func (e *editor) insertFigure(im BlogImage) {
	e.insert(pictureMD(im), "Picture added", "Write its description between the square brackets."+captionTip)
}

func (e *editor) insertBanner(im BlogImage) {
	e.insert(pictureMD(im)+" {.banner}", "Banner added", "It spans the whole article. Write its description between the square brackets."+captionTip)
}

// The templates the Code, Chart and Video buttons add: each one shows
// its syntax, to be edited in place.
const (
	codeTemplate = "```go title=\"main.go\" {2}\n" +
		"// The language goes after the fences; a title and the lines to mark\n// are optional.\nfunc main() {}\n```"
	chartTemplate = "```chart\ntype: bar\ntitle: What the chart shows\ny: Seconds\nunit: s\n\n" +
		"Category, First series, Second series\nOne, 1.2, 3.4\nTwo, 2.0, 5.1\n```"
	videoTemplate = "![Describe the video](https://www.youtube.com/watch?v=VIDEO_ID \"An optional caption\")"
)

func (e *editor) insertCode() {
	e.insert(codeTemplate, "Code block added",
		"Put the language after the opening fence: go, ts, python, rust, bash, sql and most others are highlighted.")
}

func (e *editor) insertChart() {
	e.insert(chartTemplate, "Chart added",
		"Paste rows from a spreadsheet under the settings. Types: bar, line, area, pie, donut, radar. Settings: "+chartSettings+".")
}

func (e *editor) insertVideoLink() {
	e.insert(videoTemplate, "Video added",
		"Replace the address with a YouTube or Vimeo link, and write a description between the square brackets.")
}

func (e *editor) insertVideo(v BlogVideoFile) {
	e.insert("![Describe the video]("+v.URL+")", "Video added", "Write its description between the square brackets."+captionTip)
}

// chartSettings mirrors blog.ChartSettings (the blog package is
// server-only).
const chartSettings = "type, title, caption, x, y, unit, stacked, horizontal, values, curve, min, max"

// insertGallery adds the chosen pictures as one gallery and clears the
// choice.
func (e *editor) insertGallery() {
	urls := e.picked.Peek()
	byURL := map[string]BlogImage{}
	for _, im := range e.images.Peek() {
		byURL[im.URL] = im
	}
	lines := make([]string, 0, len(urls))
	for _, u := range urls {
		if im, ok := byURL[u]; ok {
			lines = append(lines, pictureMD(im))
		}
	}
	if len(lines) < 2 {
		return
	}
	e.picked.Set([]string{})
	e.insert(strings.Join(lines, "\n"), "Gallery of "+strconv.Itoa(len(lines))+" added", "Write each picture's description between its square brackets."+captionTip)
}

func (e *editor) togglePick(url string) {
	e.picked.Update(func(list []string) []string {
		out := make([]string, 0, len(list)+1)
		for _, u := range list {
			if u != url {
				out = append(out, u)
			}
		}
		if len(out) == len(list) {
			out = append(out, url)
		}
		return out
	})
}

// AdminEditorPage edits one post: its fields, the Markdown with a live
// preview, pictures, and publishing.
func AdminEditorPage(ctx context.Context, rc *router.Context, data rx.Read[editorData]) h.Node {
	d := data.Peek()
	e := newEditor(ctx, d)
	isNew := d.Post.ID == 0
	title := "New post"
	if !isNew {
		title = "Edit post"
	}
	fieldErr := func(name string) (rx.Getter[bool], kit.Text) {
		return func(t *rx.Track) bool { return e.fields.Get(t)[name] != "" },
			kit.Fn(func(t *rx.Track) string { return e.fields.Get(t)[name] })
	}
	slugBad, slugErr := fieldErr("slug")
	isDraft := func(t *rx.Track) bool { return e.saved.Get(t).Published == "" }
	// Ctrl+S or Cmd+S saves without changing whether the post is live.
	saveKey := h.OnKeyDown(func(ev h.Event) {
		if (ev.CtrlKey() || ev.MetaKey()) && strings.EqualFold(ev.Key(), "s") {
			ev.PreventDefault()
			e.save(ctx, e.saved.Peek().Published, "Saved")
		}
	})
	return adminPage(ctx, title, e.toast.Node, func(ctx context.Context) h.Node {
		actions := []slot{
			func(ctx context.Context) h.Node {
				return h.Span(saveState.Sheet(), h.Attr("aria-live", "polite"), h.Text(func(t *rx.Track) string {
					switch {
					case e.busy.Get(t):
						return "Saving…"
					case e.dirty(t):
						return "Unsaved changes"
					case e.id == 0:
						return "Not saved yet"
					}
					return "All changes saved"
				}))
			},
			func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
					if isDraft(t) {
						return "Save draft"
					}
					return "Save"
				}), Leading: cue("check"), Shortcut: "Control+S", Variant: kit.Secondary, Busy: e.busy.Get,
					Common:  kit.Common{Size: kit.SizeMd},
					OnClick: func() { e.save(ctx, e.saved.Peek().Published, "Saved") }})
			},
			func(ctx context.Context) h.Node {
				return h.IfElse(isDraft, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Publish"), Leading: cue("send"), Busy: e.busy.Get, Common: kit.Common{Size: kit.SizeMd, Attrs: []h.Item{cta.Sheet()}},
						OnClick: func() { e.save(ctx, time.Now().UTC().Format(time.RFC3339), "Published") }})
				}, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Unpublish"), Leading: cue("arrow-left"), Variant: kit.Secondary, Busy: e.busy.Get,
						Common:       kit.Common{Size: kit.SizeMd},
						ConfirmLabel: kit.Lit("Press again to unpublish"),
						OnClick:      func() { e.save(ctx, "", "Moved back to drafts") }})
				})
			},
		}
		return h.Div(editorWrap.Sheet(), saveKey,
			h.Header(adminTop.Sheet(),
				h.Div(h.P(heroRole.Sheet(), signature(ctx), router.Link("/admin/posts", backLink.Sheet(), h.T("Posts"))),
					h.H1(adminTitle.Sheet(), h.T(title))),
				row(ctx, actions...)),
			problem(e.failed),
			h.Div(editorMeta.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Title"), Name: "title", Required: true, MaxLength: 200, Value: e.title,
					OnInput: func(v string) {
						if !e.slugTouched {
							e.slug.Set(slugify(v))
						}
					}}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Address"), Name: "slug", Prefix: kit.Lit("/blog/"), MaxLength: 80, NoSpellcheck: true, Value: e.slug,
					Invalid: slugBad, Error: slugErr, OnInput: func(string) { e.slugTouched = true },
					Common: kit.Common{Description: kit.Lit("Lowercase words joined by hyphens. Changing it after publishing breaks old links.")}}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Summary"), Name: "summary", Multiline: true, Rows: 2, AutoGrow: true, MaxLength: 400, Value: e.summary,
					Common: kit.Common{Description: kit.Lit("One or two sentences for the list, search results and link previews.")}}),
				widgets.TagInput(ctx, widgets.TagInputOpts{Label: kit.Lit("Tags"), Tags: e.tags, Max: 12, Placeholder: kit.Lit("Type a tag, then Enter"),
					Validate: func(tag string) kit.Text {
						if len(tag) > 32 {
							return kit.Lit("Keep tags under 32 characters.")
						}
						return kit.Text{}
					}}),
			),
			h.Div(editorPanes.Sheet(),
				h.Div(editorPane.Sheet(),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Post, in Markdown"), Name: "body", Multiline: true, Rows: 24, AutoGrow: true, Value: e.body, Selection: e.caret,
						Common:  kit.Common{Attrs: []h.Item{bodyField.Sheet(), h.OnFocus(func(h.Event) { e.entered = true })}},
						OnInput: func(string) { e.refreshPreview(ctx) }}),
					h.Div(blockBar.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "Add to the post"),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Code"), Leading: cue("code"), Variant: kit.Secondary, OnClick: e.insertCode,
							Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Add a code block")}}),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Chart"), Leading: cue("chart"), Variant: kit.Secondary, OnClick: e.insertChart,
							Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Add a chart")}}),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("YouTube or Vimeo"), Leading: cue("play"), Variant: kit.Secondary, OnClick: e.insertVideoLink,
							Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Add a YouTube or Vimeo video")}}),
					),
					h.P(meta.Sheet(), h.Text(func(t *rx.Track) string {
						n := e.words.Get(t)
						return strconv.Itoa(n) + " words, about " + strconv.Itoa(max(1, (n+110)/220)) + " min to read"
					})),
				),
				h.Section(editorPane.Sheet(), previewPane.Sheet(), h.Attr("aria-labelledby", "preview-title"),
					h.H2(paneTitle.Sheet(), h.ID("preview-title"), h.T("Preview")),
					h.Key(e.previewN.Get, func(ctx context.Context, _ int) h.Node {
						blocks := e.preview.Peek()
						if len(blocks) == 0 {
							return h.P(meta.Sheet(), h.T("The post appears here as you write."))
						}
						v := newLightbox(ctx, viewerPics(nil, blocks))
						return h.Div(postBlocks(ctx, blocks, v, 0), v.Node(ctx))
					}),
					e.pics.node(ctx),
				),
			),
			pictures(ctx, e),
			h.If(func(*rx.Track) bool { return !isNew }, func(ctx context.Context) h.Node {
				return h.Section(dangerZone.Sheet(), h.Attr("aria-labelledby", "delete-title"),
					h.H2(paneTitle.Sheet(), h.ID("delete-title"), h.T("Delete this post")),
					h.P(meta.Sheet(), h.T("It disappears from the blog and the feed. Pictures stay in the library.")),
					h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete post"), Variant: kit.Danger, ConfirmLabel: kit.Lit("Press again to delete"),
						OnClick: func() {
							app.Go(e.ctx, func(ctx context.Context) {
								if _, err := AdminDelete.Call(ctx, e.id); err != nil {
									e.failed.Set(messageOf(err))
									return
								}
								rc.Navigate("/admin/posts", router.WithReplace())
							})
						}})))
			}),
		)
	})
}

// libraryPics are the uploaded pictures for the viewer, and where url is.
func libraryPics(all []BlogImage, url string) (out []widgets.LightboxImage, at int) {
	for i, im := range all {
		p := lightboxPic(im.URL, im.Name)
		p.Width, p.Height = im.Width, im.Height
		out = append(out, p)
		if im.URL == url {
			at = i
		}
	}
	return out, at
}

// pictures is the upload zone and the library of uploaded pictures.
func pictures(ctx context.Context, e *editor) h.Node {
	return h.Section(picturesBox.Sheet(), h.Attr("aria-labelledby", "pictures-title"),
		h.H2(paneTitle.Sheet(), h.ID("pictures-title"), h.T("Pictures and videos")),
		widgets.FileDrop(ctx, widgets.FileDropOpts{Title: kit.Lit("Upload pictures and videos"),
			Prompt: kit.Lit("Drop JPEG, PNG, GIF or WebP pictures (up to 20 MB; wider ones are resized to 2400 pixels) or MP4 and WebM videos (up to 200 MB, kept as they are) here, or press to choose."),
			Accept: "image/jpeg,image/png,image/gif,image/webp,video/mp4,video/webm", Multiple: true, Compact: true, MaxFileBytes: 200 << 20,
			OnFiles: func(files []device.File) { e.upload(ctx, files) }}),
		h.P(meta.Sheet(), h.Attr("aria-live", "polite"), h.Text(func(t *rx.Track) string {
			if n := e.uploading.Get(t); n > 0 {
				return "Uploading " + strconv.Itoa(n) + "…"
			}
			return ""
		})),
		h.Div(galleryBar.Sheet(),
			h.P(meta.Sheet(), h.Attr("aria-live", "polite"), h.Text(func(t *rx.Track) string {
				switch n := len(e.picked.Get(t)); n {
				case 0:
					return "For a gallery, choose two or more pictures with Add to gallery."
				case 1:
					return "1 picture chosen for a gallery. Choose at least one more."
				default:
					return strconv.Itoa(n) + " pictures chosen for a gallery, in the order shown."
				}
			})),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
				if n := len(e.picked.Get(t)); n >= 2 {
					return "Insert gallery of " + strconv.Itoa(n)
				}
				return "Insert gallery"
			}), Variant: kit.Secondary, Leading: cue("plus"), OnClick: func() { e.insertGallery() },
				Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return len(e.picked.Get(t)) < 2 }}}),
			h.If(func(t *rx.Track) bool { return len(e.picked.Get(t)) > 0 }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Clear choice"), Variant: kit.Ghost, OnClick: func() { e.picked.Set([]string{}) },
					Common: kit.Common{Size: kit.SizeSm}})
			}),
		),
		h.Div(pictureGrid.Sheet(), h.ForSlice(e.images.Get, func(im BlogImage) string { return im.Name }, func(a, b BlogImage) bool { return a == b },
			func(ctx context.Context, item rx.Read[BlogImage], _ rx.Read[int]) h.Node {
				im := item.Peek()
				isCover := func(t *rx.Track) bool { return e.cover.Get(t) == im.URL }
				place := func(t *rx.Track) int { return slices.Index(e.picked.Get(t), im.URL) + 1 }
				return h.Figure(pictureCard.Sheet(),
					e.pics.link(im.URL, func() ([]widgets.LightboxImage, int) { return libraryPics(e.images.Peek(), im.URL) },
						h.Attr("aria-label", "View picture "+im.Name+" full screen"),
						h.Img(pictureThumb.Sheet(), h.Src(im.URL), h.Alt(""), h.Attr("width", strconv.Itoa(im.Width)), h.Attr("height", strconv.Itoa(im.Height)), h.Group(lazy()...))),
					h.Figcaption(meta.Sheet(), h.T(strconv.Itoa(im.Width)+" × "+strconv.Itoa(im.Height))),
					h.Div(pictureActs.Sheet(),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Insert"), Variant: kit.Secondary, OnClick: func() { e.insertFigure(im) },
							Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Insert picture " + im.Name + " into the post")}}),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Banner"), Variant: kit.Ghost, OnClick: func() { e.insertBanner(im) },
							Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Insert picture " + im.Name + " as a banner")}}),
						// The badge is the picture's place in the gallery.
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add to gallery"), Variant: kit.Ghost, Pressed: func(t *rx.Track) bool { return place(t) > 0 },
							Badge: kit.Fn(func(t *rx.Track) string {
								if n := place(t); n > 0 {
									return strconv.Itoa(n)
								}
								return ""
							}),
							OnClick: func() { e.togglePick(im.URL) },
							Common:  kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Choose picture " + im.Name + " for a gallery")}}),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
							if isCover(t) {
								return "Cover"
							}
							return "Make cover"
						}), Variant: kit.Ghost, Pressed: isCover,
							OnClick: func() {
								if e.cover.Peek() == im.URL {
									e.cover.Set("")
								} else {
									e.cover.Set(im.URL)
								}
							}, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Use picture " + im.Name + " as the cover")}}),
					))
			})),
		h.If(func(t *rx.Track) bool { return len(e.videos.Get(t)) > 0 }, func(ctx context.Context) h.Node {
			return h.Div(videoList.Sheet(),
				h.H3(paneTitle.Sheet(), h.T("Videos")),
				h.Ul(videoRows.Sheet(), h.ForSlice(e.videos.Get, func(v BlogVideoFile) string { return v.Name }, func(a, b BlogVideoFile) bool { return a == b },
					func(ctx context.Context, item rx.Read[BlogVideoFile], _ rx.Read[int]) h.Node {
						v := item.Peek()
						return h.Li(videoRow.Sheet(),
							h.Video(videoThumb.Sheet(), h.Src(v.URL+"#t=0.1"), h.Attr("preload", "metadata"), h.Attr("muted", ""), h.Attr("aria-hidden", "true")),
							h.Span(meta.Sheet(), h.T(v.Name+", "+megabytes(v.Bytes))),
							kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Insert"), Variant: kit.Secondary, OnClick: func() { e.insertVideo(v) },
								Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Insert video " + v.Name + " into the post")}}))
					})))
		}),
	)
}

// megabytes is a file size for people.
func megabytes(n int64) string {
	if n < 1<<20 {
		return strconv.FormatInt(max(1, n>>10), 10) + " KB"
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
}

// accountName is a hidden username field. There is only one author, but
// password managers need a name to save the password against.
func accountName() h.Node {
	return h.Input(h.Attr("type", "text"), h.Attr("name", "username"), h.Attr("autocomplete", "username"),
		h.Attr("value", "earlcameron.com editor"), h.Attr("hidden", ""), h.Attr("aria-hidden", "true"), h.Attr("tabindex", "-1"))
}

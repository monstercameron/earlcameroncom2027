//go:build !js || !wasm

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/earlcameroncom2027/chat"
	"github.com/monstercameron/earlcameroncom2027/pages"
)

// CanvasPath is where a canvas lives. The address never changes: not when it
// gets a new version, nor when the owner changes who can open it.
const CanvasPath = "/canvas/"

// serveCanvas answers everything under a canvas's address:
//
//	/canvas/<id>           the canvas on a page of its own
//	/canvas/<id>/embed     the same without the bar, for the chat page
//	/canvas/<id>/page      a web page or drawing itself, in its sandbox
//	/canvas/<id>/file/<f>  a picture in it
//	/canvas/<id>/download  its source, for the owner; ?as= for another format
//	/canvas/<id>/sheet     change a sheet, for the owner (POST)
//	/canvas/<id>/chart/<c> a chart in a sheet
//	/canvas/<id>/slides    change a deck, for the owner (POST), or read a slide
//	/canvas/<id>/change    ask Glimmer about it, for the owner (POST), and how that goes
//	/canvas/<id>/ask       what the page inside asks the model (POST)
//	/canvas/<id>/notebook  what the page inside asks of the notebook (POST)
//	/canvas/<id>/tool      a connector's tool, for the page inside (POST)
//	/canvas/draw/<lang>    the page that draws a reply's diagrams
//	/canvas/<id>/state     what the page inside saves, for the owner (POST)
//	/canvas/<id>/db        a query on the page's own database (POST)
//	/canvas/<id>/data.db   that database, for the owner to keep
//
// People see the newest version. The owner can ask for another with ?v=.
func serveCanvas(w http.ResponseWriter, r *http.Request, rest string) {
	id, what, _ := strings.Cut(rest, "/")
	what, file, _ := strings.Cut(what, "/")
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	if id == "draw" {
		h.Set("Cache-Control", "public, max-age=3600")
		h.Set("X-Robots-Tag", "noindex")
		serveBoxed(w, r, "diagram", what, "", "")
		return
	}
	owner := sessionOf(r.Context()).ok
	if id == "run" {
		if p, ok := previews.get(what); ok && owner {
			serveBoxed(w, r, p.Kind, p.Lang, p.Content, "")
		} else {
			noCanvas(w, r, owner)
		}
		return
	}
	var a chat.Canvas
	err := chat.ErrNotFound
	if chatBackend != nil {
		a, err = chatBackend.Store.Canvas(r.Context(), id)
	}
	if err != nil || !owner && (a.Access == chat.AccessOwner || a.ID != id) {
		if err != nil && !errors.Is(err, chat.ErrNotFound) {
			chatBackend.Log.ErrorContext(r.Context(), "canvas", "err", err)
		}
		noCanvas(w, r, owner)
		return
	}
	if a.Access != chat.AccessPublic {
		h.Set("X-Robots-Tag", "noindex, nofollow")
	}
	if a.Access == chat.AccessOwner && openable(r.Context(), chat.Conv{Locked: a.Hidden}) != nil {
		if r.Method == http.MethodPost {
			failJSON(w, http.StatusLocked, "this is locked again")
			return
		}
		plainPage{Title: "This is locked", Body: `<p>It belongs to a locked chat. Open the chat with your password, then load this page again.</p><p><a href="/chat?` + html.EscapeString(url.Values{"c": {a.ConvID}}.Encode()) + `">Open the chat</a></p>`, Mode: siteMode(r), Frame: "'self'", Status: http.StatusLocked}.write(w)
		return
	}
	if what == "change" {
		changeCanvas(w, r, a, owner)
		return
	}
	if what == "state" && r.Method == http.MethodPost {
		saveCanvasState(w, r, a, owner)
		return
	}
	if what == "db" && r.Method == http.MethodPost {
		queryCanvas(w, r, a, owner)
		return
	}
	if what == "slides" && owner && r.Method == http.MethodGet {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		text, _, err := chatBackend.Store.CanvasContent(r.Context(), a.ID, 0)
		if err != nil {
			failJSON(w, http.StatusInternalServerError, "it couldn't be opened just now")
			return
		}
		q := r.URL.Query()
		text, ok := chatBackend.Store.SeenSlide(a.ID, q.Get("by"), q.Get("at"), text, n)
		if !ok {
			failJSON(w, http.StatusNotFound, "that slide was deleted")
			return
		}
		answerJSON(w, http.StatusOK, map[string]string{"text": text})
		return
	}
	if what == "slides" && r.Method == http.MethodPost {
		editDeck(w, r, a, owner)
		return
	}
	if what == "cell" && owner && a.Kind == "sheet" && r.Method == http.MethodGet {
		cellHistory(w, r, a)
		return
	}
	if what == "sheet" && r.Method == http.MethodPost {
		editSheet(w, r, a, owner)
		return
	}
	if what == "board" && r.Method == http.MethodPost {
		editCanvas(w, r, a, owner, "board", func(in chat.BoardEdit) chat.CanvasEdit { return chat.CanvasEdit{Board: &in} }, func(_ chat.BoardEdit, d chat.CanvasSaved) string { return boardLines(d.Text) })
		return
	}
	if what == "touch" && r.Method == http.MethodPost {
		editPage(w, r, a, owner)
		return
	}
	if what == "picture" && r.Method == http.MethodPost {
		keepPicture(w, r, owner)
		return
	}
	if what == "tool" && r.Method == http.MethodPost {
		toolFromPage(w, r, a, owner)
		return
	}
	if what == "notebook" && r.Method == http.MethodPost {
		bookFromPage(w, r, a, owner)
		return
	}
	if what == "ask" && r.Method == http.MethodPost {
		askFromPage(w, r, a, owner)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	text, n, err := chatBackend.Store.CanvasContent(r.Context(), a.ID, askedVersion(r, owner))
	if err != nil {
		noCanvas(w, r, owner)
		return
	}
	live := framedKind(a.Kind)
	switch {
	case what == "page" && boxedKind(a.Kind):
		if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "iframe" {
			http.Redirect(w, r, CanvasPath+a.ID, http.StatusSeeOther) // it belongs in its frame
			return
		}
		if a.Access == chat.AccessPublic {
			h.Set("X-Robots-Tag", "noindex, indexifembedded")
		}
		if owner && r.URL.Query().Get("touch") != "" && canTouch(a.Kind) {
			boxed(w, sandboxCSP(r, ""))
			_, _ = io.WriteString(w, chatBackend.Carried(r.Context(), speaksHere(r, touchable(a.Kind, text))))
			return
		}
		serveBoxed(w, r, a.Kind, a.Lang, text, a.Sites)
	case what == "chart" && a.Kind == "sheet":
		serveSheetChart(w, r, text, file)
	case what == "file":
		f, err := chatBackend.Store.File(r.Context(), file)
		if err != nil || !f.Image || !strings.Contains(text, chat.FilePrefix+f.ID) {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", f.Mime)
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeFile(w, r, chatBackend.Store.Blob(f))
	case what == "download" && owner:
		saveCanvas(w, r, a, n, text, r.URL.Query().Get("as"))
	case what == "app.webmanifest": // the page can be installed as an app
		h.Set("Content-Type", "application/manifest+json")
		at := CanvasPath + a.ID
		_ = json.NewEncoder(w).Encode(map[string]any{"name": a.Title, "short_name": cutText(a.Title, 24), "id": at, "start_url": at, "scope": at, "display": "standalone", "background_color": bgDark, "theme_color": bgDark,
			"icons": []map[string]string{{"src": "/favicon.svg", "sizes": "any", "type": "image/svg+xml"}, {"src": "/apple-touch-icon.png", "sizes": "180x180", "type": "image/png"}}})
	case what == "data.db" && owner:
		sendCanvasData(w, r, a)
	case what == "" || what == "embed" && (live || a.Sites != ""):
		canvasPage(w, r, a, text, n, owner, what == "embed")
	default:
		noCanvas(w, r, owner)
	}
}

// askedVersion is the version to use: the newest (0), unless the owner asks.
func askedVersion(r *http.Request, owner bool) int {
	if !owner {
		return 0
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("v"))
	return max(n, 0)
}

// sameSite refuses a POST from another site. The owner's cookie is
// SameSite=Lax, so it wouldn't come along either; the page in the sandbox
// can't post here itself and has to ask the page around it.
func sameSite(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" {
		return s == "same-origin"
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	return true
}

// canvasCalls slows down strangers using a page's database.
var canvasCalls = limiter{every: 20 * time.Millisecond, burst: 300}

// limiter lets each key have a burst, then one event at a time.
type limiter struct {
	mu    sync.Mutex
	every time.Duration
	burst int
	next  map[string]time.Time // when the key's burst is whole again
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.next == nil || len(l.next) > 10_000 {
		l.next = map[string]time.Time{}
	}
	t := l.next[key]
	if t.Before(now) {
		t = now
	}
	if t.Sub(now) > l.every*time.Duration(l.burst-1) {
		return false
	}
	l.next[key] = t.Add(l.every)
	return true
}

// queryCanvas runs one of the queries the page declares (chat.CanvasData).
func queryCanvas(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	answer := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	fail := func(code int, msg string) { answer(code, map[string]string{"error": msg}) }
	if !sameSite(r) {
		fail(http.StatusForbidden, "that isn't allowed from another site")
		return
	}
	var in struct {
		Query  string         `json:"query"`
		Values map[string]any `json:"values"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			fail(http.StatusRequestEntityTooLarge, "that is too much for one query (1 MB)")
			return
		}
		fail(http.StatusBadRequest, "values must be an object")
		return
	}
	if !owner && !canvasCalls.allow(a.ID, time.Now()) {
		w.Header().Set("Retry-After", "2")
		fail(http.StatusTooManyRequests, "too many people are using this at once; try again in a moment")
		return
	}
	text, _, err := chatBackend.Store.CanvasContent(r.Context(), a.ID, askedVersion(r, owner))
	var d *chat.CanvasData
	if err == nil && a.Kind == "html" {
		d, err = chat.CanvasDataOf(text)
	}
	var out chat.CanvasRows
	if err == nil {
		out, err = chatBackend.Store.RunCanvas(r.Context(), a.ID, d, in.Query, in.Values, owner)
	}
	var mine *chat.CanvasDataError
	switch {
	case err == nil:
		answer(http.StatusOK, out)
	case errors.As(err, &mine):
		fail(http.StatusUnprocessableEntity, mine.Error())
	default:
		chatBackend.Log.ErrorContext(r.Context(), "canvas query", "err", err)
		fail(http.StatusInternalServerError, "the database couldn't be used just now")
	}
}

func sendCanvasData(w http.ResponseWriter, r *http.Request, a chat.Canvas) {
	dir, err := os.MkdirTemp("", "canvas")
	if err == nil {
		defer os.RemoveAll(dir)
		err = chatBackend.Store.CopyCanvasData(r.Context(), a.ID, filepath.Join(dir, "data.db"))
	}
	if errors.Is(err, chat.ErrNotFound) {
		http.Error(w, "This page hasn't saved anything in its database yet.", http.StatusNotFound)
		return
	}
	if err != nil {
		chatBackend.Log.ErrorContext(r.Context(), "canvas data", "err", err)
		http.Error(w, "Couldn't copy the database", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", attachment(a.Title+".db"))
	http.ServeFile(w, r, filepath.Join(dir, "data.db"))
}

// noCanvas says the same whether a canvas doesn't exist or isn't shared.
func noCanvas(w http.ResponseWriter, r *http.Request, owner bool) {
	body := `<p>There's no canvas here, or it isn't shared.</p><p>`
	if !owner {
		body += `If it's yours, <a href="/admin/login?next=` + html.EscapeString(url.QueryEscape(r.URL.Path)) + `">sign in to open it</a>. `
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	plainPage{Title: "Nothing to see here", Body: body + `<a href="/">Go to earlcameron.com</a></p>`, Mode: siteMode(r), Status: http.StatusNotFound}.write(w)
}

// siteMode is the mode the visitor uses on the rest of the site.
func siteMode(r *http.Request) string {
	if m := pages.RequestMode(r); m != "" {
		return m
	}
	return "dark"
}

func saveCanvasState(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	if !owner || !sameSite(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chat.MaxCanvasState))
	if err != nil {
		http.Error(w, "Too much to save", http.StatusRequestEntityTooLarge)
		return
	}
	var v map[string]string
	if json.Unmarshal(b, &v) != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if len(v) == 0 {
		b = nil
	}
	if err := chatBackend.Store.SetCanvasState(r.Context(), a.ID, string(b)); err != nil {
		chatBackend.Log.ErrorContext(r.Context(), "canvas state", "err", err)
		http.Error(w, "Couldn't save", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func canvasExt(a chat.Canvas) string {
	if ext := map[string]string{"markdown": ".md", "slides": ".md", "html": ".html", "react": ".tsx", "svg": ".svg", "sheet": ".csv", "board": ".jsonl"}[a.Kind]; ext != "" {
		return ext
	}
	if a.Kind == "diagram" {
		if a.Lang == "mermaid" {
			return ".mmd"
		}
		return ".json"
	}
	if ext := map[string]string{"go": "go", "javascript": "js", "js": "js", "typescript": "ts", "ts": "ts", "python": "py", "rust": "rs", "bash": "sh", "sql": "sql", "css": "css", "json": "json", "yaml": "yaml"}[strings.ToLower(a.Lang)]; ext != "" {
		return "." + ext
	}
	return ".txt"
}

// canvasCSS lays a web page or drawing out over the whole window.
const canvasCSS = `html:has([data-full]),html:has([data-full]) body{height:100%}html:has([data-full]) body{display:grid;grid-template:auto minmax(0,1fr)/minmax(0,1fr)}[data-full]{grid-row:2;box-sizing:border-box;width:100%;max-width:none;padding:0}[data-full] iframe{display:block;height:100%;border:0;border-radius:0}
[data-bar]{display:flex;flex-wrap:wrap;align-items:baseline;gap:.1rem 1.1rem;padding:.55rem 1.25rem;border-bottom:1px solid var(--line);font-size:1rem;line-height:1.4}[data-bar] h1{font:600 1.1rem/1.4 Garamond,Georgia,serif;margin:0;margin-inline-end:auto;overflow-wrap:anywhere}[data-bar] :is(a,span){color:var(--soft)}[data-bar] a:is(:hover,:focus-visible){color:var(--fg)}main [data-bar]{padding-inline:0;margin-bottom:2rem}main [data-bar] h1{flex:1 0 100%;font:400 clamp(2.2rem,6vw,3.4rem)/1.05 Italiana,Didot,serif;margin-bottom:.35em}@media print{[data-bar]{display:none}}`

func canvasPage(w http.ResponseWriter, r *http.Request, a chat.Canvas, text string, n int, owner, embed bool) {
	p := plainPage{Title: a.Title, Mode: siteMode(r), Frame: "'none'", CSS: canvasCSS, NoHeader: true}
	esc := html.EscapeString
	// Everyone gets the title and where it comes from; the owner also sees
	// who else can open it, and the way back to the chat.
	asks := owner && !embed && n == a.Versions && canAsk(a)
	bar := `<header data-bar><h1>` + esc(a.Title) + `</h1>`
	if owner {
		if n != a.Versions {
			bar += `<span>Version ` + strconv.Itoa(n) + ` of ` + strconv.Itoa(a.Versions) + `</span>`
		}
		back := url.Values{"a": {a.ID}}
		if a.ConvID != "" {
			back.Set("c", a.ConvID)
			if a.Edited != "" {
				back.Set("m", a.Edited)
				back.Set("c", a.EditedIn)
			}
		}
		bar += `<span>` + map[string]string{chat.AccessOwner: "Only you can open this", chat.AccessLink: "Anyone with the link can open this", chat.AccessPublic: "Public"}[a.Access] + `</span><a href="/chat?` + esc(back.Encode()) + `">Open in the chat</a>`
		if asks {
			bar += `<button type="button" data-asks>Ask Glimmer</button><span data-asked role="status"></span>`
		}
	} else {
		bar += `<span>Made with Glimmer, Earl Cameron's own AI model</span><a href="/">earlcameron.com</a>`
	}
	bar += `</header>`
	if a.Access != chat.AccessOwner {
		p.Head = `<meta property="og:title" content="` + esc(a.Title) + `"><meta property="og:type" content="website"><meta property="og:site_name" content="Earl Cameron"><meta property="og:url" content="` + siteURL + CanvasPath + a.ID + `"><meta property="og:image" content="` + siteURL + `/og/home.png"><meta name="twitter:card" content="summary_large_image">`
	}
	if a.Access == chat.AccessPublic && !embed {
		p.Index = true
		p.Head += `<link rel="canonical" href="` + siteURL + CanvasPath + a.ID + `">`
	}
	if !embed {
		p.Head += `<link rel="manifest" crossorigin="use-credentials" href="` + CanvasPath + a.ID + `/app.webmanifest">`
	}
	shown := func() string { // what an editor starts from
		if !owner || n != a.Versions {
			return ""
		}
		return chatBackend.Store.Shown(a.ID, text)
	}
	only := func(is bool, s string) string {
		if is {
			return s
		}
		return ""
	}
	switch a.Kind {
	case "html", "svg", "react", "diagram":
		v := ""
		if n != a.Versions {
			v = "?v=" + strconv.Itoa(n)
		}
		conf := map[string]any{"id": a.ID, "page": CanvasPath + a.ID + "/page" + v, "db": CanvasPath + a.ID + "/db" + v, "owner": owner}
		if owner {
			conf["state"], _ = chatBackend.Store.CanvasState(r.Context(), a.ID)
		}
		touch := owner && embed && n == a.Versions && canTouch(a.Kind) && r.URL.Query().Get("touch") != ""
		if touch {
			conf["page"] = CanvasPath + a.ID + "/page?touch=1"
		}
		p.Script = frameScript("outer", conf)
		p.CSS += pageButton + dialogCSS
		p.Full = `<main data-full><iframe title="` + esc(a.Title) + `" ` + sandboxAttr + ` referrerpolicy="no-referrer"></iframe></main>`
		if touch {
			p.CSS += toolsCSS + touchCSS
			p.Script += frameScript("edit", nil) + frameScript("touchbar", map[string]any{"id": a.ID, "at": CanvasPath + a.ID, "page": conf["page"], "shown": shown(), "text": text})
			p.Full = touchBar + p.Full
		}
		if embed {
			p.Frame = "'self'" // the chat page shows this one
		} else {
			p.Full = bar + p.Full
		}
	case "slides":
		p.CSS += deckTheme() + deckCSS
		edit := owner && n == a.Versions
		p.Full = deckPage(text, canvasSources(r, a), CanvasPath+a.ID+"/file/", owner, edit)
		p.ownPage()
		p.Script += frameScript("deck", map[string]any{"id": a.ID, "owner": owner, "edit": edit, "at": shown(), "text": only(edit, text)})
		p.framed(bar, embed)
	case "sheet":
		p.CSS += sheetCSS
		p.ownPage()
		edit := owner && n == a.Versions
		p.Full = sheetPage(a.ID, text, edit)
		p.Script += frameScript("sheet", map[string]any{"id": a.ID, "owner": edit, "noted": cellNotes(r.Context(), a.ID, owner), "at": shown(), "text": only(edit, text)})
		p.framed(bar, embed)
	case "board":
		p.CSS += toolsCSS + boardCSS
		p.ownPage()
		edit := owner && n == a.Versions
		p.Full = boardPage(text, edit)
		p.Script += frameScript("board", map[string]any{"id": a.ID, "title": a.Title, "owner": edit, "at": shown(), "text": only(edit, text)})
		p.framed(bar, embed)
	case "markdown":
		body := chat.HTML(text, canvasSources(r, a))
		p.Body = bar + strings.ReplaceAll(body, `="`+chat.FilePrefix, `="`+CanvasPath+a.ID+`/file/`)
	default:
		p.Body = bar + chat.CodeHTML(a.Lang, text)
	}
	if embed && a.Sites != "" {
		p.Frame = "'self' " + a.Sites
	}
	if asks {
		if !strings.Contains(p.CSS, dialogCSS) {
			p.CSS += pageButton + dialogCSS + toolsCSS
		}
		p.CSS += asksCSS
		p.Script += frameScript("asks", map[string]any{"id": a.ID})
	}
	p.write(w)
}

// framed puts the bar on top, or lets the chat page show it without one.
func (p *plainPage) framed(bar string, embed bool) {
	p.CSS += `main{max-width:none;padding:0}`
	if embed {
		p.Frame = "'self'"
	} else {
		p.Full = bar + p.Full
	}
}

// canvasSources are what a document's numbered citations point to.
func canvasSources(r *http.Request, a chat.Canvas) []chat.Source {
	kept, _ := chatBackend.Store.CanvasSources(r.Context(), a.ID)
	if a.ConvID == "" {
		return kept
	}
	all, err := chatBackend.Store.Messages(r.Context(), a.ConvID)
	if err != nil {
		return kept
	}
	return append(kept, citable(all, chat.Message{})...)
}

// CanvasAddress is a public canvas, for the sitemap.
type CanvasAddress struct {
	Path    string
	Updated time.Time
}

// PublicCanvases are the canvases the owner opened to everyone.
func PublicCanvases(ctx context.Context) ([]CanvasAddress, error) {
	if chatBackend == nil {
		return nil, nil
	}
	l, err := chatBackend.Store.PublicCanvases(ctx)
	var out []CanvasAddress
	for _, a := range l {
		out = append(out, CanvasAddress{CanvasPath + a.ID, a.Updated})
	}
	return out, err
}

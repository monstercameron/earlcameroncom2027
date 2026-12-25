//go:build !js || !wasm

package ui

import (
	"cmp"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// The scripts of canvas pages. A browser runs only JavaScript in a page
// without the Wasm client, and these pages load in a frame.
//
//go:embed frame/*.js
var frameFiles embed.FS

// frameScript is one of them, without its comments. CONFIG in it becomes conf.
func frameScript(name string, conf any) string {
	b, err := frameFiles.ReadFile("frame/" + name + ".js")
	if err != nil {
		panic(err)
	}
	s := frameComment.ReplaceAllString(string(b), "")
	if strings.Contains(s, "SNAP") {
		s = strings.Replace(s, "SNAP", strings.TrimSpace(frameScript("snap", nil)), 1)
	}
	if conf != nil {
		var j strings.Builder
		_ = json.NewEncoder(&j).Encode(conf) // escapes <, > and &
		s = strings.Replace(s, "CONFIG", strings.TrimSpace(j.String()), 1)
	}
	return s
}

var frameComment = regexp.MustCompile(`(?m)^\s*//.*\n|^\s+`)

var shim, drawShim = `<script>` + frameScript("shim", nil) + frameScript("look", nil) + `</script>`, `<script>` + frameScript("draw", nil) + `</script>` + drawStyle

const drawStyle = `<style>:root{color-scheme:light dark}body{margin:0;padding:.75rem;font:15px/1.5 Georgia,serif;color:light-dark(#1D2327,#E8ECEA);position:relative}#out{overflow:auto;display:grid;justify-items:center}#out>svg{display:block;height:auto}#out.vega-embed{display:block;padding:0}#bar{display:flex;gap:.25rem;justify-content:flex-end;margin-top:.5rem}#bar button{font:inherit;font-size:14px;color:inherit;background:none;border:0;border-radius:6px;padding:.3rem .6rem;min-height:32px;cursor:pointer}#bar button:hover{background:light-dark(#0001,#fff2)}#bar button:focus-visible{outline:2px solid currentcolor}:root:fullscreen{background:light-dark(#fff,#171B1E)}:root:fullscreen body{min-height:100vh;box-sizing:border-box;display:grid;grid-template-rows:1fr auto}:root:fullscreen #out{align-items:center}</style>`

// sandboxCSP confines a page the model wrote. Its origin is opaque, so it
// can't use this site's cookies or read its pages, and it can't load or send
// anything but this site's own libraries: a page that was tricked into it has
// nowhere to send a secret.
func sandboxCSP(r *http.Request, sites string) string {
	host := r.Host
	if strings.ContainsAny(host, " \t\r\n;,") {
		host = ""
	}
	libSrc, fontSrc := "", ""
	if host != "" {
		libSrc = " " + host + chat.LibPath
		fontSrc = " " + host + "/canvas/lib/fonts/"
	}
	// connect-src lets it fetch the owner's files that are inside it
	// (chat.Carried). It begins a policy because of GoWebFrameWerks#235.
	return "sandbox allow-scripts allow-modals allow-forms allow-pointer-lock allow-downloads; frame-ancestors " + strings.TrimSpace("'self' "+sites) + ", connect-src data: blob:; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob:" + libSrc + "; " +
		"style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:" + fontSrc + "; worker-src blob:; form-action 'none'; base-uri 'none'"
}

var htmlTop = regexp.MustCompile(`(?is)^\s*(?:<!--.*?-->\s*)*(?:<!doctype[^>]*>)?\s*(?:<!--.*?-->\s*)*(?:<html\b[^>]*>)?\s*(?:<head\b[^>]*>)?`)

// sandboxed is the page to run in the sandbox. It begins with the shim
// (frame/shim.js), before anything of the page's own.
func sandboxed(kind, lang, text string) string {
	switch kind {
	case "svg":
		return `<!doctype html><meta charset="utf-8"><title></title><style>html,body{margin:0;block-size:100%}body{display:grid;place-items:center}svg{max-inline-size:100%;max-block-size:100vh}</style>` + shim + text
	case "diagram":
		text = chat.Drawing(lang, text)
	default:
		text = chat.Runnable(kind, text)
	}
	top := htmlTop.FindString(text)
	rest := text[len(top):]
	if !strings.Contains(strings.ToLower(top), "<!doctype") {
		top = "<!doctype html>" + top
	}
	if kind == "diagram" {
		return top + shim + drawShim + rest
	}
	return top + shim + rest
}

// touchable is a page or a drawing to be changed by pressing on it.
func touchable(kind, text string) string {
	if kind != "react" {
		text = chat.Marked(text)
	}
	page := sandboxed(kind, "", text)
	return strings.Replace(page, shim, shim+`<script>`+frameScript("touch", nil)+`</script>`, 1)
}

func canTouch(kind string) bool { return kind == "html" || kind == "svg" || kind == "react" }

const touchCSS = `[data-touch-bar]{grid-row:1;border-bottom:1px solid var(--line);min-width:0}[data-tools-row]{padding-block:.5rem}[data-tools-row] label{display:inline-flex;align-items:center;gap:.4rem;font-size:1rem}[data-tools-row] input[type=color]{inline-size:2.5rem;block-size:2.5rem;padding:.2rem;border:1px solid var(--line);border-radius:6px;background:var(--bg);cursor:pointer}[data-tools-row] input:disabled{opacity:.4;cursor:default}[data-hint]{margin:0;padding:.5rem 1.25rem 0;color:var(--soft);font-size:1rem;line-height:1.4}@media (max-width:40rem){[data-tools-row]{flex-wrap:nowrap;overflow-x:auto;padding-inline:.75rem}[data-tools-row]>*{flex:none}[data-hint]{padding-inline:.75rem}}`

// touchBar is what the owner can do to the part that is chosen.
var touchBar = func() string {
	b := func(do, label, more string) string {
		return `<button type="button" data-do="` + do + `"` + more + `>` + label + `</button>`
	}
	const press = ` aria-pressed="false"`
	return `<div data-touch-bar><p data-hint>Press a part of the page to change it. Words can be typed in place.</p><div data-tools-row role="toolbar" aria-label="Change the page"><label>Colour <input type="color" data-do="color"></label><label>Behind <input type="color" data-do="back"></label>` +
		b("smaller", "Smaller", "") + b("larger", "Larger", "") + b("bold", "Bold", press) + b("italic", "Italic", press) +
		`<select data-do="align" aria-label="Alignment"><option value="">Align</option><option value="left">Left</option><option value="center">Centre</option><option value="right">Right</option></select>` +
		b("space", "Size and space", "") + b("picture", "Picture", "") + b("link", "Link", "") + b("copy", "Copy", "") + b("remove", "Delete", "") + b("ask", "Ask Glimmer", "") + b("undo", "Undo", "") + b("redo", "Redo", "") + `<span data-said role="status"></span></div></div>`
}()

// editPage makes a change that the owner made on the page itself.
func editPage(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	if !canTouch(a.Kind) {
		failJSON(w, http.StatusBadRequest, "this can't be changed here")
		return
	}
	editCanvas(w, r, a, owner, a.Kind, func(in chat.TouchEdit) chat.CanvasEdit {
		return chat.CanvasEdit{Page: &in}
	}, func(in chat.TouchEdit, d chat.CanvasSaved) string { // the page shows small changes itself, and loads again for others
		if d.Joined || d.Text == d.Was && in.Do != "all" || slices.Contains([]string{"remove", "copy", "picture", "restore"}, in.Do) {
			return "again"
		}
		return ""
	})
}

// boxed says what a page in a sandbox may reach. The policies about scripts
// and pictures say nothing of calls between browsers and of names looked up
// ahead, so those have their own.
func boxed(w http.ResponseWriter, csp string, sites ...string) {
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("X-DNS-Prefetch-Control", "off")
	l := []string{"response-origin"}
	for _, s := range sites {
		l = append(l, strconv.Quote(s))
	}
	w.Header().Set("Connection-Allowlist", "("+strings.Join(l, " ")+")")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
}

// serveBoxed writes a page into its sandbox.
// Other sites can show it if sites names them.
func serveBoxed(w http.ResponseWriter, r *http.Request, kind, lang, text, sites string) {
	boxed(w, sandboxCSP(r, sites))
	_, _ = io.WriteString(w, chatBackend.Carried(r.Context(), speaksHere(r, sandboxed(kind, lang, text))))
}

// speaksHere keeps the speech of a page on the owner's device in Lockdown
// (frame/shim.js).
func speaksHere(r *http.Request, page string) string {
	if !sessionOf(r.Context()).ok || !chatBackend.Lockdown(r.Context()) {
		return page
	}
	return strings.Replace(page, shim, `<script data-here>`+strings.TrimPrefix(shim, `<script>`), 1)
}

// previews are the programs the owner tried out last, to run in a frame.
var previews previewList

type previewList struct {
	mu   sync.Mutex
	last []ChatNewDocIn // Title is its address here
}

func (l *previewList) add(d ChatNewDocIn) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	d.Title = rand.Text()
	l.last = append(l.last, d)
	l.last = l.last[max(0, len(l.last)-30):]
	return d.Title
}

func (l *previewList) get(id string) (ChatNewDocIn, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range l.last {
		if d.Title == id {
			return d, true
		}
	}
	return ChatNewDocIn{}, false
}

// ---- Slides and sheets --------------------------------------------------------------------------

const pageButton = `[data-present],dialog button,dialog a{font:inherit;color:var(--bg);background:var(--fg);border:1px solid var(--fg);border-radius:6px;padding:.35rem 1rem;min-height:2.75rem;box-sizing:border-box;cursor:pointer;text-decoration:none;display:inline-flex;align-items:center}:is([data-present],dialog button,dialog a):focus-visible{outline:2px solid var(--fg);outline-offset:3px}`

// ownPage is what a page of our own that fills a canvas needs.
func (p *plainPage) ownPage() {
	p.Script = frameScript("own", nil) + frameScript("edit", nil)
	p.CSS += pageButton + dialogCSS + `[data-snap] :is([data-tools-row],[data-find],[data-hint],[data-under],[data-notes],[data-tabs],[data-unchart],[data-grip],[data-filter],[data-more]){display:none!important}[data-snap] [data-sheet]{max-height:none;overflow:visible}`
	p.Img = " data: blob:" // for the pictures it makes of itself
}

const dialogCSS = `dialog{color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;max-width:28rem;padding:1.25rem}dialog::backdrop{background:#0008}dialog p{margin:0 0 1rem;overflow-wrap:anywhere}dialog [data-was]{list-style:none;margin:0 0 1rem;padding:0;display:grid;gap:.75rem;max-height:50vh;overflow:auto}dialog [data-was] li{display:grid;justify-items:start;gap:.15rem;overflow-wrap:anywhere}dialog [data-was] small{color:var(--soft);font-size:1rem}dialog button{background:none;color:var(--fg)}`

func answerJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func failJSON(w http.ResponseWriter, code int, msg string) {
	answerJSON(w, code, map[string]string{"error": msg})
}

// pageAsks slows down a page that asks the model in a loop.
var pageAsks = limiter{every: 2 * time.Second, burst: 20}

// askFromPage lets a page use the model, when the owner is the one looking.
func askFromPage(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	switch {
	case !sameSite(r):
		failJSON(w, http.StatusForbidden, "that isn't allowed from another site")
		return
	case !owner:
		failJSON(w, http.StatusForbidden, "only this page's owner can use Glimmer here")
		return
	case !pageAsks.allow(a.ID, time.Now()):
		failJSON(w, http.StatusTooManyRequests, "this page is asking too often; try again in a moment")
		return
	}
	var in struct{ Prompt, System string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 400_000)).Decode(&in) != nil || strings.TrimSpace(in.Prompt) == "" {
		failJSON(w, http.StatusBadRequest, "ask needs some text, up to 400,000 characters")
		return
	}
	system := "You answer a web page that you made for its owner. Give exactly what the page asks for, with nothing around it: if it asks for JSON, only JSON, with no code fence."
	out, err := chatBackend.Model.Ask(r.Context(), "none", cmp.Or(in.System, system), in.Prompt, 8000)
	if err != nil {
		msg := "Glimmer couldn't answer just now"
		if errors.Is(err, chat.ErrOffline) {
			msg = "Glimmer can't be reached"
		}
		failJSON(w, http.StatusBadGateway, msg)
		return
	}
	answerJSON(w, http.StatusOK, map[string]string{"text": out})
}

// ---- Copies to keep --------------------------------------------------------------------------------

// LibFiles holds the libraries of canvas pages, to put in a page that is
// downloaded. The server sets it.
var LibFiles fs.FS

var libTag = regexp.MustCompile(`<script crossorigin src="` + regexp.QuoteMeta(chat.LibPath) + `([\w.-]+)"></script>`)

// alone is a page with its libraries inside, so it works from a file.
func alone(kind, lang, text string) string {
	return libTag.ReplaceAllStringFunc(sandboxed(kind, lang, text), func(tag string) string {
		if LibFiles == nil {
			return tag
		}
		b, err := fs.ReadFile(LibFiles, path.Join("lib/2", libTag.FindStringSubmatch(tag)[1]))
		if err != nil {
			return tag
		}
		return `<script>` + strings.ReplaceAll(string(b), "</script", `<\/script`) + `</script>`
	})
}

// saveCanvas sends a canvas as a file: as it is, or as another format.
func saveCanvas(w http.ResponseWriter, r *http.Request, a chat.Canvas, n int, text, as string) {
	send := func(b []byte, ext, mime string) {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Disposition", attachment(a.Title+ext))
		_, _ = w.Write(b)
	}
	pics := func(id string) []byte { return chatBackend.Pic(r.Context(), id) }
	cited := text
	if a.Kind == "markdown" {
		for _, s := range canvasSources(r, a) {
			if n := "[" + strconv.Itoa(s.N) + "]"; strings.Contains(text, n) && !strings.Contains(cited, "\n"+n+": ") {
				cited += "\n\n" + n + ": " + s.URL
			}
		}
	}
	var b []byte
	var err error
	switch {
	case as == "":
		if a.Kind == "sheet" {
			text = chat.PlainSheet(text)
		}
		if a.Kind == "html" || a.Kind == "svg" {
			text = chatBackend.Carried(r.Context(), text)
		}
		send([]byte(text), canvasExt(a), "application/octet-stream")
		return
	case as == "docx" && a.Kind == "markdown":
		send(chat.Docx(a.Title, cited, pics), ".docx", docxType)
		return
	case as == "changes" && a.Kind == "markdown" && n > 1: // with what changed since the version before marked
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		if from < 1 || from >= n {
			from = n - 1
		}
		was, _, err := chatBackend.Store.CanvasContent(r.Context(), a.ID, from)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		send(chat.DocxChanges(a.Title, was, text, pics), ".docx", docxType)
		return
	case as == "pdf" && a.Kind == "markdown":
		b, err = chat.PDF(a.Title, cited, pics)
	case as == "pdf" && a.Kind == "slides":
		b, err = chat.DeckPDF(a.Title, text, pics)
	case as == "pptx" && a.Kind == "slides":
		send(chat.PPTX(a.Title, text, pics), ".pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation")
		return
	case as == "xlsx" && a.Kind == "sheet":
		if b, err = chat.XLSX(chat.Sheets(text)); err == nil {
			send(b, ".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
			return
		}
	case as == "html" && boxedKind(a.Kind):
		send([]byte(chatBackend.Carried(r.Context(), alone(a.Kind, a.Lang, text))), ".html", "text/html; charset=utf-8")
		return
	case as == "html" && a.Kind == "markdown":
		send([]byte(standalone(r, a.Title, chat.HTML(text, canvasSources(r, a)), "")), ".html", "text/html; charset=utf-8")
		return
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		chatBackend.Log.ErrorContext(r.Context(), "canvas download", "as", as, "err", err)
		http.Error(w, "It couldn't be made just now.", http.StatusInternalServerError)
		return
	}
	send(b, ".pdf", "application/pdf")
}

const docxType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

var picSrc = regexp.MustCompile(`(src|href)="` + chat.FilePrefix + `([^"]+)"`)

// standalone is a page that needs nothing else: its pictures are inside it.
func standalone(r *http.Request, title, body, css string) string {
	body = picSrc.ReplaceAllStringFunc(body, func(m string) string {
		v := picSrc.FindStringSubmatch(m)
		if v[1] == "href" {
			return `href="#"`
		}
		b := chatBackend.Pic(r.Context(), v[2])
		if b == nil {
			return m
		}
		return `src="data:image/jpeg;base64,` + b64(b) + `"`
	})
	// The scripts that draw a diagram stay behind, so its source shows.
	body = strings.ReplaceAll(drawFrame.ReplaceAllString(body, ""), `<pre hidden="">`, `<pre>`)
	css = fontRule.ReplaceAllString(shareCSS, "") + css
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>` + html.EscapeString(title) + `</title><style>` + css + `</style></head><body><main><header><h1>` + html.EscapeString(title) + `</h1></header>` + body + `</main></body></html>`
}

var drawFrame = regexp.MustCompile(`<iframe data-draw.*?</iframe>`)

var fontRule = regexp.MustCompile(`@font-face\{[^}]*\}`)

// exportChat saves a conversation as Word, PDF or a web page.
func exportChat(w http.ResponseWriter, r *http.Request, v chat.Copied, as string) {
	send := func(b []byte, mime string) {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Disposition", attachment(v.Title+"."+as))
		_, _ = w.Write(b)
	}
	pics := func(id string) []byte { return chatBackend.Pic(r.Context(), id) }
	switch as {
	case "docx":
		send(chat.Docx(v.Title, v.Book(), pics), docxType)
	case "pdf":
		b, err := chat.PDF(v.Title, v.Book(), pics)
		if err != nil {
			chatBackend.Log.ErrorContext(r.Context(), "chat export", "as", as, "err", err)
			http.Error(w, "It couldn't be made just now.", http.StatusInternalServerError)
			return
		}
		send(b, "application/pdf")
	default:
		send([]byte(standalone(r, v.Title, copyHTML(v, chat.FilePrefix, ""), copyCSS)), "text/html; charset=utf-8")
	}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

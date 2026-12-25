//go:build !js || !wasm

package ui

import (
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/chat"
)

// serveHook runs a task whose web address was called. Who calls it learns
// only that it worked.
func serveHook(w http.ResponseWriter, r *http.Request, token string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	say := func(status int, s string) { w.WriteHeader(status); _, _ = io.WriteString(w, s+"\n") }
	if chatBackend == nil {
		say(http.StatusNotFound, "There is nothing here.")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		say(http.StatusMethodNotAllowed, "Send a POST request to run this task.")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chat.HookBody))
	if err != nil {
		say(http.StatusRequestEntityTooLarge, "That is too much; send 64 kB at most.")
		return
	}
	switch err := chatBackend.CallHook(r.Context(), token, string(b)); {
	case err == nil:
		say(http.StatusAccepted, "The task is running.")
	case errors.Is(err, chat.ErrNotFound):
		say(http.StatusNotFound, "There is nothing here.")
	case errors.Is(err, chat.ErrTooSoon), errors.Is(err, chat.ErrBusy):
		w.Header().Set("Retry-After", "30")
		say(http.StatusTooManyRequests, "The task has just been called. Try again in a moment.")
	default:
		say(http.StatusConflict, "The task didn't start. It may be paused.")
	}
}

// ChatFiles serves what the chat has outside the app: attachments, exports
// and the install manifest, to the signed-in owner only; canvases, to whoever
// the owner lets in; and copies of chats, to anyone who has the link.
func ChatFiles(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if token, ok := strings.CutPrefix(p, "/share/"); ok {
			serveShare(w, r, token)
			return
		}
		if token, ok := strings.CutPrefix(p, "/hook/"); ok {
			serveHook(w, r, token)
			return
		}
		if rest, ok := strings.CutPrefix(p, CanvasPath); ok {
			serveCanvas(w, r, rest)
			return
		}
		rest, ok := strings.CutPrefix(p, "/chat/")
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		kind, rest, _ := strings.Cut(rest, "/")
		if chatBackend == nil || !sessionOf(r.Context()).ok || r.Method != http.MethodGet && r.Method != http.MethodHead && kind != "view" && kind != "share" && kind != "speech" {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		switch kind {
		case "view":
			serveView(w, r, rest)
		case "speech":
			serveSpeech(w, r, rest)
		case "file":
			f, err := chatBackend.Store.File(r.Context(), rest)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", f.Mime)
			if !f.Image {
				h.Set("Content-Disposition", attachment(f.Name))
			}
			h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
			h.Set("Cache-Control", "private, max-age=31536000, immutable")
			http.ServeFile(w, r, chatBackend.Store.Blob(f))
		case "page": // of a PDF, as a picture
			id, n, _ := strings.Cut(rest, "/")
			f, err := chatBackend.Store.File(r.Context(), id)
			page, _ := strconv.Atoi(n)
			var b []byte
			if err == nil {
				if b, err = os.ReadFile(chatBackend.Store.Blob(f)); err == nil {
					b, err = chat.PDFPage(b, page-1, 110)
				}
			}
			if err != nil {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", "image/jpeg")
			h.Set("Cache-Control", "private, max-age=86400")
			_, _ = w.Write(b)
		case "tile": // of the map
			var z, x, y int
			_, err := fmt.Sscanf(rest, "%d/%d/%d.png", &z, &x, &y)
			var b []byte
			if err == nil {
				b, err = chatBackend.Web.Tile(r.Context(), z, x, y)
			}
			if err != nil {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", "image/png")
			h.Set("Cache-Control", "private, max-age=1209600")
			_, _ = w.Write(b)
		case "chart.svg":
			src, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("s"))
			c := blog.ParseChart(string(src))
			if err != nil || c.Error != "" {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", "image/svg+xml")
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
			_, _ = io.WriteString(w, c.SVG())
		case "export.json", "backup.zip":
			if chatBackend.Store.LockedCount(r.Context()) > 0 && !unlocks.open(r.Context()) {
				plainPage{Title: "Some chats are locked", Body: `<p>This would hold what they say. Open your locked chats with your password first, then save it again.</p><p><a href="/chat?view=settings">Back to the settings</a></p>`, Mode: siteMode(r), Status: http.StatusLocked}.write(w)
				return
			}
			if kind == "backup.zip" {
				h.Set("Content-Type", "application/zip")
				h.Set("Content-Disposition", attachment("glimmer-backup-"+time.Now().Format("2006-01-02")+".zip"))
				if err := chatBackend.Backup(r.Context(), w); err != nil {
					chatBackend.Log.ErrorContext(r.Context(), "chat backup", "err", err)
					panic(http.ErrAbortHandler) // so that the browser doesn't take half a backup for a whole one
				}
				return
			}
			h.Set("Content-Type", "application/json")
			h.Set("Content-Disposition", attachment("glimmer-chats.json"))
			if err := chatBackend.ExportAll(r.Context(), w); err != nil {
				chatBackend.Log.ErrorContext(r.Context(), "chat export", "err", err)
			}
		case "skills.zip":
			h.Set("Content-Type", "application/zip")
			h.Set("Content-Disposition", attachment("skills.zip"))
			if err := chatBackend.ZipSkills(r.Context(), w, r.URL.Query()["id"]...); err != nil {
				chatBackend.Log.ErrorContext(r.Context(), "chat skills", "err", err)
				panic(http.ErrAbortHandler)
			}
		case "oauth": // where a connector's sign-in page sends the owner back to
			p := plainPage{Title: "You're signed in", Body: "<p>You can close this tab and go back to your chat.</p>", Mode: siteMode(r)}
			if err := chatBackend.SignedIn(r.URL.Query()); err != nil {
				s := err.Error()
				p.Title, p.Status, p.Body = "That didn't work", http.StatusBadRequest, "<p>"+html.EscapeString(strings.ToUpper(s[:1])+s[1:])+".</p>"
			}
			h.Set("Cache-Control", "no-store")
			h.Set("Referrer-Policy", "no-referrer")
			p.write(w)
		case "export.md":
			v, ok := copyFor(w, r)
			if !ok {
				return
			}
			h.Set("Content-Type", "text/markdown; charset=utf-8")
			h.Set("Content-Disposition", attachment(v.Title+".md"))
			_, _ = w.Write([]byte(v.Markdown()))
		case "export.docx", "export.pdf", "export.html":
			if v, ok := copyFor(w, r); ok {
				exportChat(w, r, v, strings.TrimPrefix(kind, "export."))
			}
		case "print":
			v, ok := copyFor(w, r)
			if !ok {
				return
			}
			plainPage{Title: v.Title, Body: copyHTML(v, chat.FilePrefix, ""), CSS: copyCSS, Frame: "'self'"}.write(w)
		case "share": // from the menu of a phone where the chat is installed
			takeShared(w, r)
		case "worker.js":
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Service-Worker-Allowed", "/chat")
			h.Set("Cache-Control", "no-cache")
			_, _ = io.WriteString(w, chatWorker)
		case "app.webmanifest":
			h.Set("Content-Type", "application/manifest+json")
			_, _ = w.Write([]byte(`{"name":"Glimmer","short_name":"Glimmer","start_url":"/chat","scope":"/chat","display":"standalone","background_color":"` + bgDark + `","theme_color":"` + bgDark +
				`","share_target":{"action":"/chat/share","method":"POST","enctype":"multipart/form-data","params":{"title":"title","text":"text","url":"url","files":[{"name":"files","accept":["image/*","audio/*","text/*","application/pdf",".docx",".xlsx",".pptx",".csv",".md",".json",".zip"]}]}},"icons":[{"src":"/favicon.svg","sizes":"any","type":"image/svg+xml"},{"src":"/apple-touch-icon.png","sizes":"180x180","type":"image/png"}]}`))
		default:
			http.NotFound(w, r)
		}
	})
}

// copyFor is the chat to save or print, unless it is locked.
func copyFor(w http.ResponseWriter, r *http.Request) (chat.Copied, bool) {
	id := r.URL.Query().Get("c")
	cv, err := chatBackend.Store.Conv(r.Context(), id)
	if err == nil {
		err = openable(r.Context(), cv)
	}
	var v chat.Copied
	if err == nil {
		v, err = chatBackend.Copy(r.Context(), id)
	}
	if err != nil {
		http.NotFound(w, r)
	}
	return v, err == nil
}

// chatWorker shows notifications while no page is open. A browser only runs
// JavaScript for this. (Werks's worker also keeps copies of pages, which
// private ones shouldn't have.)
const chatWorker = `self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", e => e.waitUntil(self.clients.claim()));
const pages = () => self.clients.matchAll({ type: "window", includeUncontrolled: true });
self.addEventListener("push", e => {
  let m = {};
  try { m = e.data.json(); } catch {}
  e.waitUntil(self.registration.showNotification(m.title || "Glimmer", { body: m.body || "", icon: m.icon, tag: m.tag, renotify: !!m.tag, data: { url: m.url || "/chat" } }));
});
self.addEventListener("notificationclick", e => {
  e.notification.close();
  const url = new URL(e.notification.data.url, self.location.origin);
  if (url.origin !== self.location.origin) return;
  e.waitUntil(pages().then(async l => {
    const p = l.find(p => p.url === url.href) || l.find(p => new URL(p.url).pathname === "/chat");
    if (!p) return self.clients.openWindow(url.href);
    await p.focus();
    if (p.url !== url.href) return p.navigate(url.href).catch(() => self.clients.openWindow(url.href));
  }));
});
`

func attachment(name string) string {
	safe := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || strings.ContainsRune(`"\\/`, r) {
			return '-'
		}
		return r
	}, name)
	return `attachment; filename="` + safe + `"`
}

// shareCSS is the look of a shared page: the site's faces and colours,
// without its client.
const shareCSS = `@font-face{font-family:Italiana;src:url(/fonts/italiana-latin-400-normal.woff2)format("woff2");font-display:swap}@font-face{font-family:Garamond;src:url(/fonts/eb-garamond-latin-400-normal.woff2)format("woff2");font-display:swap}@font-face{font-family:Garamond;font-weight:600;src:url(/fonts/eb-garamond-latin-600-normal.woff2)format("woff2");font-display:swap}@font-face{font-family:Garamond;font-style:italic;src:url(/fonts/eb-garamond-latin-400-italic.woff2)format("woff2");font-display:swap}
:root{color-scheme:light dark;--bg:light-dark(` + bgLight + `,` + bgDark + `);--fg:light-dark(#1D2327,#E8ECEA);--soft:light-dark(#4A555B,#B4BDB8);--line:light-dark(#8A9599,#6B777C);--code:#171B1E}
body{margin:0;background:var(--bg);color:var(--fg);font:1.1875rem/1.65 Garamond,Georgia,serif}main{max-width:44rem;margin:0 auto;padding:2.5rem 1.25rem 4rem;overflow-wrap:anywhere}
h1{font:400 clamp(2.2rem,6vw,3.4rem)/1.05 Italiana,Didot,serif;margin:0 0 .4em;text-wrap:balance}h2{font-size:1.35em;line-height:1.25;margin:1.6em 0 .5em}header p,footer{color:var(--soft);font-style:italic}footer{margin-top:3rem;border-top:1px solid var(--line);padding-top:1rem}
a{color:inherit;text-underline-offset:.2em}img{max-width:100%;height:auto}blockquote{margin:1em 0;padding-left:1rem;border-left:3px solid var(--line);color:var(--soft)}
code{font-family:ui-monospace,Menlo,Consolas,monospace;font-size:.84em}figure{margin:1em 0;background:var(--code);color:#E8ECEA;border-radius:6px}figcaption{display:flex;justify-content:space-between;padding:.5rem 1rem 0;color:#B4BDB8;font-style:italic;font-size:.9em}figcaption button{display:none}pre{margin:0;padding:.6rem 1rem 1rem;overflow:auto;line-height:1.55}
[data-t=k]{color:#8FA9F0}[data-t=t]{color:#7FD1D8}[data-t=f],[data-t=g]{color:#FF9B8C}[data-t=s]{color:#9ED6A5}[data-t=n],[data-t=a]{color:#E8B865}[data-t=c]{color:#98A39D;font-style:italic}[data-t=m]{color:#C7A2F2}
[data-md=table]{overflow-x:auto}table{border-collapse:collapse}th,td{padding:.4em 1.2em .4em 0;text-align:left;vertical-align:top;border-bottom:1px solid var(--line)}iframe{width:100%;height:80vh;border:1px solid var(--line);border-radius:6px;background:#fff}
[data-tools]{display:none}figure:is([data-md=drawing],[data-md=draft]){background:none;color:inherit}iframe[data-draw]{height:22rem;background:none}figure[data-md=draft]{border:1px solid var(--line);padding:.25rem 1rem}figure[data-md=draft] figcaption{padding:.25rem 0;color:var(--soft)}`

// serveShare is a copy of a chat, for anyone with the link: plain HTML, no
// scripts, out of search engines. Links made before canvases had their own
// addresses can also hold a document or, at /share/<token>/page, a web page.
func serveShare(w http.ResponseWriter, r *http.Request, token string) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	token, page, _ := strings.Cut(token, "/")
	if chatBackend == nil || token == "" {
		http.NotFound(w, r)
		return
	}
	s, err := chatBackend.Store.Share(r.Context(), token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if s.Kind == "copy" {
		serveCopy(w, r, s, page)
		return
	}
	live := boxedKind(s.Kind)
	if page == "page" && live {
		serveBoxed(w, r, s.Kind, "", s.Snapshot, "")
		return
	}
	body := ""
	if live {
		body = `<iframe src="/share/` + token + `/page" title="` + html.EscapeString(s.Title) + `" ` + sandboxAttr + `></iframe>`
	} else {
		body = chat.HTML(s.Snapshot, nil)
	}
	plainPage{Title: s.Title, By: "Shared by Earl Cameron, " + s.Created.Format("2 January 2006"), Body: body, Mode: siteMode(r), Foot: shareFoot}.write(w)
}

const shareFoot = `<footer>Written with Glimmer, Earl's own AI model. It can be wrong. <a href="/">earlcameron.com</a></footer>`

// plainPage is a page without the site's client: a chat to print, something
// shared, a canvas. The fields in HTML must already be safe.
// fitDrawings gives each frame that holds a drawing the height it asks for.
const fitDrawings = `addEventListener("message",e=>{const h=e.data&&e.data.canvasHeight;if(h>0)for(const f of document.querySelectorAll("iframe[data-draw]"))if(f.contentWindow===e.source)f.style.height=Math.min(h+2,4000)+"px"});`

type plainPage struct {
	Title, By  string // text
	Body, Foot string // HTML inside main
	Full       string // HTML in place of main
	Head       string // more HTML for the head
	CSS        string
	Script     string // needs no escaping; it gets the page's nonce
	Mode       string // light, dark or "" to follow the device
	Frame      string // who may frame it, "'none'" if empty
	Img        string // more places for pictures, after a space
	Index      bool   // search engines may list it
	NoHeader   bool   // Body has its own h1
	Status     int
}

func (p plainPage) write(w http.ResponseWriter) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	nonce := base64.RawStdEncoding.EncodeToString(b)
	title := html.EscapeString(p.Title)
	csp := "default-src 'none'; style-src 'nonce-" + nonce + "'; font-src 'self'; img-src 'self'" + p.Img + "; frame-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors " + cmp.Or(p.Frame, "'none'")
	head, css := p.Head, shareCSS+p.CSS
	if !p.Index {
		head += `<meta name="robots" content="noindex">`
	}
	if p.Mode != "" {
		css += `@media screen{:root{color-scheme:` + p.Mode + `}}`
	}
	main := p.Full
	if main == "" {
		if !p.NoHeader {
			main = `<header><h1>` + title + `</h1>`
			if p.By != "" {
				main += "<p>" + html.EscapeString(p.By) + "</p>"
			}
			main += `</header>`
		}
		main = `<main>` + main + p.Body + p.Foot + `</main>`
	}
	if strings.Contains(main, "<iframe data-draw") {
		p.Script += fitDrawings
	}
	if p.Script != "" {
		csp += "; connect-src 'self'; script-src 'nonce-" + nonce + "'"
		main += `<script nonce="` + nonce + `">` + p.Script + `</script>`
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", csp)
	if p.Status != 0 {
		w.WriteHeader(p.Status)
	}
	_, _ = io.WriteString(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>`+title+
		`</title><link rel="icon" href="/favicon.svg">`+head+`<style nonce="`+nonce+`">`+css+`</style></head><body>`+main+`</body></html>`)
}

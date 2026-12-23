//go:build !js || !wasm

package ui

import (
	"cmp"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// viewPath is where a connector's page about a tool call lives.
const viewPath = "/chat/view/"

// serveView answers for the pages that connectors give (chat.View), to the
// owner:
//
//	/chat/view/<id>        the page around it
//	/chat/view/<id>/page   the page itself, in its sandbox
//	/chat/view/<id>/state  what it saves (POST)
//	/chat/view/<id>/note   what it wants the model to know (POST)
//	/chat/view/<id>/tool   a tool of its connector (POST)
//	/chat/view/<id>/read   something to read from its connector (POST)
func serveView(w http.ResponseWriter, r *http.Request, rest string) {
	id, what, _ := strings.Cut(rest, "/")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodPost {
		if !sameSite(r) {
			failJSON(w, http.StatusForbidden, "that isn't allowed from another site")
			return
		}
		viewAsks(w, r, id, what)
		return
	}
	v, err := chatBackend.Store.View(r.Context(), id, what == "page")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if what == "page" {
		if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "iframe" {
			http.Redirect(w, r, viewPath+id, http.StatusSeeOther)
			return
		}
		if chatBackend.Lockdown(r.Context()) {
			v.CSP = chat.ViewCSP{}
		}
		boxed(w, viewCSP(v.CSP), slices.Concat(v.CSP.Connect, v.CSP.Resource, v.CSP.Frame, v.CSP.Base)...)
		page := sandboxed("html", "", v.Page)
		if v.Old {
			page = strings.Replace(page, shim, shim+openaiShim, 1)
		}
		_, _ = io.WriteString(w, speaksHere(r, page))
		return
	}
	conf := map[string]any{"id": viewPrefix + id, "at": viewPath + id, "page": viewPath + id + "/page", "owner": true, "state": v.State, "tool": v.About, "copy": v.Copy, "csp": v.CSP, "look": viewLook,
		"start": map[string]any{"input": json.RawMessage(v.Args), "result": json.RawMessage(v.Result)}}
	allow := sandboxAttr
	if v.Copy {
		allow = strings.Replace(allow, `allow="fullscreen"`, `allow="fullscreen; clipboard-write"`, 1)
	}
	title := v.Title + ", from " + v.From
	p := plainPage{Title: title, Mode: siteMode(r), Frame: "'self'", NoHeader: true, CSS: canvasCSS + pageButton + dialogCSS + `[data-full] iframe{background:none}`,
		Script: frameScript("host", nil) + frameScript("outer", conf),
		Full:   `<main data-full><iframe title="` + html.EscapeString(title) + `" ` + allow + ` referrerpolicy="no-referrer"></iframe></main>`}
	p.write(w)
}

var openaiShim = `<script>` + frameScript("openai", nil) + `</script>`

func viewAsks(w http.ResponseWriter, r *http.Request, id, what string) {
	var in struct {
		Tool, URI, Text, OK string
		Args                map[string]any
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chat.MaxCanvasState))
	saved := map[string]string{}
	if err == nil && what == "state" {
		err = json.Unmarshal(b, &saved)
	} else if err == nil {
		err = json.Unmarshal(b, &in)
	}
	if err != nil {
		failJSON(w, http.StatusBadRequest, "that isn't what is expected here, or too much of it")
		return
	}
	var out any
	switch what {
	case "state":
		err = chatBackend.Store.SetViewState(r.Context(), id, string(b))
	case "note":
		err = chatBackend.Store.SetViewNote(r.Context(), id, in.Text)
	case "tool":
		if !pageTools.allow(id, time.Now()) {
			failJSON(w, http.StatusTooManyRequests, "this page is asking too often; try again in a moment")
			return
		}
		out, err = chatBackend.CallFromView(r.Context(), id, in.Tool, in.Args, in.OK)
	case "read":
		out, err = chatBackend.ReadFromView(r.Context(), id, in.URI)
	default:
		err = chat.ErrNotFound
	}
	answerPage(w, out, err)
}

// pageTools slows down a page that asks for tools over and over.
var pageTools = limiter{every: 300 * time.Millisecond, burst: 40}

// toolFromPage calls a connector's tool for a page in a canvas.
func toolFromPage(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	var in struct {
		Tool, OK string
		Args     map[string]any
	}
	switch {
	case !sameSite(r):
		failJSON(w, http.StatusForbidden, "that isn't allowed from another site")
	case !owner:
		failJSON(w, http.StatusForbidden, "only this page's owner can use connectors here")
	case !pageTools.allow(a.ID, time.Now()):
		failJSON(w, http.StatusTooManyRequests, "this page is asking too often; try again in a moment")
	case json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil:
		failJSON(w, http.StatusBadRequest, "a tool needs its name and an object with its arguments")
	default:
		out, err := chatBackend.CallFromCanvas(r.Context(), a.ID, in.Tool, in.Args, in.OK)
		answerPage(w, out, err)
	}
}

// pageBook does so for the notebook, which an app may ask often.
var pageBook = limiter{every: 30 * time.Millisecond, burst: 200}

// bookFromPage reads or changes the owner's notebook for an app.
func bookFromPage(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	var in struct {
		Do, OK string
		Args   map[string]any
	}
	switch {
	case !sameSite(r):
		failJSON(w, http.StatusForbidden, "that isn't allowed from another site")
	case !owner:
		failJSON(w, http.StatusForbidden, "only this page's owner can use their notebook")
	case !pageBook.allow(a.ID, time.Now()):
		failJSON(w, http.StatusTooManyRequests, "this page is asking too often; try again in a moment")
	case json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in) != nil:
		failJSON(w, http.StatusBadRequest, "the notebook needs an object with what to do")
	default:
		out, err := chatBackend.BookFromCanvas(r.Context(), a.ID, in.Do, in.Args, in.OK)
		if err == nil && in.Do != "list" && in.Do != "state" {
			chatBackend.Tell(chat.Event{Kind: "shelf"}) // the open pages look again
		}
		answerPage(w, out, err)
	}
}

// answerPage writes the answer to a page. That the owner has to agree first
// is an answer too, and so is a tool that failed.
func answerPage(w http.ResponseWriter, out any, err error) {
	var ask *chat.PageAsk
	switch {
	case errors.As(err, &ask):
		answerJSON(w, http.StatusOK, map[string]any{"ask": ask})
	case errors.Is(err, chat.ErrNotFound):
		failJSON(w, http.StatusNotFound, "there is nothing here")
	case err != nil:
		failJSON(w, http.StatusOK, strings.TrimPrefix(err.Error(), "chat: "))
	case out == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		answerJSON(w, http.StatusOK, map[string]any{"out": out})
	}
}

// viewCSP lets a connector's page reach the sites that it named, and nothing
// else. Its origin is opaque, as a canvas's is.
func viewCSP(c chat.ViewCSP) string {
	with := func(l []string, more string) string {
		return cmp.Or(strings.TrimSpace(more+" "+strings.Join(l, " ")), "'none'")
	}
	// Two policies, and connect-src behind the comma: "fw dev" puts its own in
	// place of one that begins a part (GoWebFrameWerks#235).
	return "sandbox allow-scripts allow-modals allow-forms allow-pointer-lock allow-downloads; frame-ancestors 'self', connect-src " + with(c.Connect, "") + "; default-src 'none'; object-src 'none'; form-action 'none'; worker-src blob:" +
		"; script-src " + with(c.Resource, "'unsafe-inline' blob:") + "; style-src " + with(c.Resource, "'unsafe-inline'") + "; img-src " + with(c.Resource, "data: blob:") + "; media-src " + with(c.Resource, "data: blob:") + "; font-src " + with(c.Resource, "data:") +
		"; frame-src " + with(c.Frame, "") + "; base-uri " + with(c.Base, "")
}

// viewLook are the names that MCP Apps have for a host's colours, in ours.
var viewLook = map[string]string{
	"--color-background-primary": "light-dark(" + bgLight + "," + bgDark + ")", "--color-background-secondary": "light-dark(#EDF0EE,#1B2023)", "--color-background-tertiary": "light-dark(#E2E7E4,#252B2F)", "--color-background-inverse": "light-dark(#1D2327,#E8ECEA)",
	"--color-background-info": "light-dark(#E3EAFB,#1D2A4D)", "--color-background-danger": "light-dark(#FBE5E1,#47201A)", "--color-background-success": "light-dark(#E2F1E4,#1C3A22)", "--color-background-warning": "light-dark(#FAEFD6,#40310F)",
	"--color-text-primary": "light-dark(#1D2327,#E8ECEA)", "--color-text-secondary": "light-dark(#4A555B,#B4BDB8)", "--color-text-tertiary": "light-dark(#5C686E,#98A39D)", "--color-text-inverse": "light-dark(#FFFFFF,#101315)",
	"--color-text-info": "light-dark(#1F4BB8,#8FA9F0)", "--color-text-danger": "light-dark(#B3261E,#FF9B8C)", "--color-text-success": "light-dark(#1F6B2E,#9ED6A5)", "--color-text-warning": "light-dark(#7A5200,#E8B865)",
	"--color-border-primary": "light-dark(#8A9599,#6B777C)", "--color-border-secondary": "light-dark(#C3CBCE,#3A4348)", "--color-ring-primary": "light-dark(#1D2327,#E8ECEA)",
	"--font-sans": "Georgia, serif", "--font-mono": "ui-monospace, Menlo, Consolas, monospace",
	"--border-radius-sm": "4px", "--border-radius-md": "6px", "--border-radius-lg": "8px", "--border-width-regular": "1px",
}

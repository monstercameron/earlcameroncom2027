//go:build !js || !wasm

package ui

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// The owner can ask Glimmer about a canvas from its own page. What they write
// is a message in the chat that the canvas belongs to; the page then asks how
// it is going (frame/asks.js).

const asksCSS = `[data-asks]{font:inherit;color:var(--fg);background:none;border:1px solid var(--line);border-radius:6px;padding:.2rem .75rem;min-height:2rem;cursor:pointer}[data-asks]:hover{background:light-dark(#0001,#fff2)}[data-asks]:disabled{opacity:.5;cursor:default}[data-asks]:focus-visible{outline:2px solid var(--fg);outline-offset:2px}[data-asked]:not(:empty){flex:1 0 100%;order:9;overflow-wrap:anywhere}` +
	`dialog textarea{font:inherit;box-sizing:border-box;width:100%;min-width:min(24rem,75vw);color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:.4rem .6rem}`

func canAsk(a chat.Canvas) bool { return a.ConvID != "" }

func changeCanvas(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	ctx := r.Context()
	switch {
	case !owner:
		failJSON(w, http.StatusForbidden, "only this page's owner can use Glimmer here")
		return
	case r.Method != http.MethodGet && r.Method != http.MethodPost:
		failJSON(w, http.StatusMethodNotAllowed, "that isn't something this page does")
		return
	case r.Method == http.MethodPost && !sameSite(r):
		failJSON(w, http.StatusForbidden, "that isn't allowed from another site")
		return
	}
	cv, err := chatBackend.Store.Conv(ctx, a.ConvID)
	if err != nil {
		failJSON(w, http.StatusNotFound, "The chat this belongs to was deleted, so there's nowhere to ask.")
		return
	}
	if openable(ctx, cv) != nil {
		failJSON(w, http.StatusLocked, "The chat this belongs to is locked. Open it with your password first.")
		return
	}
	if r.Method == http.MethodGet {
		answerJSON(w, http.StatusOK, howItGoes(r, a, cv))
		return
	}
	var in struct{ Text, About string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 100_000)).Decode(&in) != nil || strings.TrimSpace(in.Text) == "" {
		failJSON(w, http.StatusBadRequest, "Write what you want first.")
		return
	}
	about := " This is about the canvas “" + a.Title + "”, which I have open on its own page."
	if in.About = clipText(strings.TrimSpace(in.About), 4000); in.About != "" {
		about = " This is about the quoted passage of the canvas “" + a.Title + "”, which I have open on its own page; leave the rest as it is."
	}
	if _, err := chatBackend.Send(ctx, chat.Ask{Conv: cv, Parent: cv.Leaf, Text: strings.TrimSpace(in.Text) + "\n\n(" + strings.TrimSpace(about) + ")", Quote: in.About, Queue: true}); err != nil {
		chatBackend.Log.ErrorContext(ctx, "canvas ask", "err", err)
		failJSON(w, http.StatusInternalServerError, "It couldn't be sent. Try again.")
		return
	}
	answerJSON(w, http.StatusOK, map[string]any{"v": a.Versions})
}

type goes struct {
	V     int    `json:"v"`
	Busy  bool   `json:"busy,omitempty"`
	Asks  bool   `json:"asks,omitempty"`
	Reply string `json:"reply,omitempty"`
}

func howItGoes(r *http.Request, a chat.Canvas, cv chat.Conv) goes {
	out := goes{V: a.Versions}
	if run := chatBackend.Running(cv.ID); run != nil {
		out.Busy, out.Asks = true, run.Asks()
		return out
	}
	if l, _ := chatBackend.Store.Queue(r.Context(), cv.ID); len(l) > 0 {
		out.Busy = true
		return out
	}
	m, err := chatBackend.Store.Message(r.Context(), cv.Leaf)
	switch {
	case err != nil || m.Role != "assistant":
	case m.Error != "":
		out.Reply = cutText(m.Error, 300)
	default:
		out.Reply = cutText(strings.Join(strings.Fields(chat.PlainText(m.Plain())), " "), 400)
	}
	return out
}

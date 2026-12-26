//go:build js && wasm

package ui

import (
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

func jobsUploadFromInput(inputID, endpoint string, done func(body string, ok bool, errMsg string)) {
	doc := js.Global().Get("document")
	el := doc.Call("getElementById", inputID)
	if el.IsNull() || el.IsUndefined() {
		done("", false, "File input not found.")
		return
	}
	files := el.Get("files")
	if files.IsNull() || files.IsUndefined() || files.Get("length").Int() == 0 {
		done("", false, "Choose a file first.")
		return
	}
	file := files.Index(0)
	fd := js.Global().Get("FormData").New()
	fd.Call("append", "file", file)
	opts := map[string]any{
		"method":      "POST",
		"body":        fd,
		"credentials": "same-origin",
	}
	var thenResp, thenText, onCatch js.Func
	thenResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer thenResp.Release()
		resp := args[0]
		ok := resp.Get("ok").Bool()
		thenText = js.FuncOf(func(_ js.Value, targs []js.Value) any {
			defer thenText.Release()
			text := targs[0].String()
			if ok {
				done(text, true, "")
			} else {
				done(text, false, text)
			}
			return nil
		})
		resp.Call("text").Call("then", thenText)
		return nil
	})
	onCatch = js.FuncOf(func(js.Value, []js.Value) any {
		defer onCatch.Release()
		done("", false, "The file did not reach the server. Check the connection and try again.")
		return nil
	})
	js.Global().Call("fetch", endpoint, opts).Call("then", thenResp).Call("catch", onCatch)
}

func jobsFocusByID(id string) {
	el := js.Global().Get("document").Call("getElementById", id)
	if !el.IsNull() && !el.IsUndefined() {
		el.Call("focus")
	}
}

// jobsOpenTab opens a posting beside the page. Its address was typed or read
// from a job board, so only a web address is followed.
func jobsOpenTab(url string) {
	if url = jobsWebURL(url); url != "" {
		js.Global().Call("open", url, "_blank", "noopener,noreferrer")
	}
}

// jobsConfirm asks at once: the router has to know whether to go on.
func jobsConfirm(question string) bool { return js.Global().Call("confirm", question).Truthy() }

// jobsBlur leaves the field that has the cursor.
func jobsBlur() {
	el := js.Global().Get("document").Get("activeElement")
	if !el.IsNull() && !el.IsUndefined() {
		el.Call("blur")
	}
}

// jobsFocusLost says that nothing has the focus. When the element that had it is
// drawn again, the browser gives it to the page as a whole.
func jobsFocusLost() bool {
	el := js.Global().Get("document").Get("activeElement")
	if el.IsNull() || el.IsUndefined() {
		return true
	}
	tag := el.Get("tagName").String()
	return tag == "BODY" || tag == "MAIN"
}

// jobsFocusFirst focuses the first match of the selector, if there is one.
func jobsFocusFirst(selector string) {
	if el := js.Global().Get("document").Call("querySelector", selector); !el.IsNull() {
		el.Call("focus")
	}
}

// jobsFocusIn says whether what has the focus is, or is inside, a match of the
// selector.
func jobsFocusIn(selector string) bool {
	el := js.Global().Get("document").Get("activeElement")
	return !el.IsNull() && !el.IsUndefined() && !el.Call("closest", selector).IsNull()
}

func jobsIsTypingTarget() bool {
	el := js.Global().Get("document").Get("activeElement")
	if el.IsNull() || el.IsUndefined() {
		return false
	}
	tag := el.Get("tagName").String()
	if tag == "INPUT" || tag == "TEXTAREA" || tag == "SELECT" {
		return true
	}
	return el.Get("isContentEditable").Bool()
}

func jobsDragDataTransfer(e h.Event, setVal string) string {
	raw, ok := e.Raw()
	if !ok || raw.IsNull() || raw.IsUndefined() {
		return ""
	}
	dt := raw.Get("dataTransfer")
	if dt.IsNull() || dt.IsUndefined() {
		return ""
	}
	if setVal != "" {
		dt.Call("setData", "text/plain", setVal)
		dt.Set("effectAllowed", "move")
		return setVal
	}
	return dt.Call("getData", "text/plain").String()
}

package ui

import "html"

// The kinds of canvas. A web page, a React component, a drawing and a
// diagram run in a sandbox; slides and sheets are pages of ours. All of those
// show in a frame; a document and code are part of the chat page.

func boxedKind(k string) bool { return k == "html" || k == "react" || k == "svg" || k == "diagram" }

// sandboxAttr confines a frame of ours that holds a page the model wrote. The
// page's own headers say the same.
const sandboxAttr = `sandbox="allow-scripts allow-modals allow-forms allow-pointer-lock allow-downloads" allow="fullscreen"`

// canvasFrame shows a canvas's page. The frame is a small page of ours that
// keeps what the page inside it saves. That one runs in a sandbox with an
// address of its own: it can't read this site, its cookies or the chats.
func canvasFrame(id, title string, n int, fit bool) string {
	how := ""
	if fit {
		how = " data-fit"
	}
	return `<iframe data-canvas="` + html.EscapeString(id) + `"` + how + ` src="` + html.EscapeString(canvasURL(id, "/embed", n)) + `" title="` + html.EscapeString(title) + `" allow="fullscreen; display-capture"></iframe>`
}

// touchFrame is a canvas's page to be changed by pressing on it.
func touchFrame(id, title string) string {
	return `<iframe data-canvas="` + html.EscapeString(id) + `" src="` + html.EscapeString(canvasURL(id, "/embed", 0)) + `?touch=1" title="` + html.EscapeString(title) + `, to be changed"></iframe>`
}

// lookFrame is the page of a canvas while the model wants to see it.
func lookFrame(id, call string) string {
	return `<iframe data-canvas="` + html.EscapeString(id) + `" data-look="` + html.EscapeString(call) + `" tabindex="-1" src="` + html.EscapeString(canvasURL(id, "/embed", 0)) + `" title="The page"></iframe>`
}

// viewFrame shows the page that a connector gave for what its tool did.
func viewFrame(id, title string) string {
	return `<iframe data-canvas="` + html.EscapeString(viewPrefix+id) + `" data-fit src="` + html.EscapeString(frameURL(viewPrefix+id)) + `" title="` + html.EscapeString(title) + `" allow="fullscreen; clipboard-write"></iframe>`
}

func framedKind(k string) bool { return boxedKind(k) || k == "slides" || k == "sheet" || k == "board" }

func docKind(k string) string {
	switch k {
	case "html", "react":
		return "Web page"
	case "svg":
		return "Drawing"
	case "diagram":
		return "Diagram"
	case "slides":
		return "Slides"
	case "sheet":
		return "Spreadsheet"
	case "board":
		return "Whiteboard"
	case "code":
		return "Code"
	}
	return "Document"
}

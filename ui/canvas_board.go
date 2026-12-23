//go:build !js || !wasm

package ui

import (
	"encoding/json"
	"html"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// A whiteboard in a canvas. The page gets what is on it as JSON, and
// frame/board.js draws it: in the page, and in the picture it is saved as.

const boardCSS = `html{height:100%}body{height:100%;display:flex;flex-direction:column;margin:0}main{flex:1;min-height:0;display:flex;flex-direction:column;width:100%;margin:0;box-sizing:border-box}[data-tools-row]{padding:.5rem .75rem;position:relative}[data-said]{position:absolute;inset:100% auto auto .75rem;margin:.4rem 0 0;z-index:1;pointer-events:none}` +
	`[data-board]{position:relative;flex:1;min-height:16rem;overflow:hidden;border-top:1px solid var(--line);background:light-dark(#F6F7F9,#15191C)}[data-board]>svg{position:absolute;inset:0;width:100%;height:100%;touch-action:none;user-select:none;-webkit-user-select:none;cursor:grab;outline:0}[data-board]>svg:focus-visible{outline:2px solid var(--fg);outline-offset:-3px}[data-board][data-mode=pen]>svg{cursor:crosshair}[data-board][data-mode=link]>svg g[data-id]{cursor:crosshair}` +
	`[data-board] g[data-id]{cursor:pointer;outline:0}[data-board] g[data-id]:focus-visible .edge,[data-board] g[data-on] .edge{stroke:light-dark(#1D4ED8,#9DB8FF);stroke-width:3}[data-board] .grip{fill:light-dark(#1D4ED8,#9DB8FF);cursor:nwse-resize}[data-board] .link{fill:light-dark(#fff,#15191C);stroke:light-dark(#1D4ED8,#9DB8FF);stroke-width:2;cursor:crosshair}` +
	`[data-board] textarea{position:absolute;box-sizing:border-box;font:16px/1.3 system-ui,sans-serif;color:#1D2327;background:#fff;border:2px solid #1D4ED8;border-radius:6px;padding:.5rem;resize:none;margin:0;min-width:9rem;min-height:4rem}[data-marquee]{position:absolute;border:1px dashed var(--fg);background:light-dark(#1D4ED81A,#9DB8FF22);pointer-events:none}` +
	`[data-empty]{position:absolute;inset:0;display:grid;place-items:center;margin:0;padding:1rem;text-align:center;color:var(--soft);pointer-events:none}[data-empty][hidden]{display:none}[data-zoom]{min-width:3.5rem;text-align:center;font-variant-numeric:tabular-nums}@media print{[data-tools-row]{display:none}}`

// boardLines is a board as its page reads it.
func boardLines(text string) string {
	l, _ := chat.Board(text)
	if l == nil {
		l = []chat.BoardItem{}
	}
	b, _ := json.Marshal(l)
	return string(b)
}

func boardPage(text string, edit bool) string {
	b := func(do, label string, more string) string {
		return `<button type="button" data-do="` + do + `"` + more + `>` + label + `</button>`
	}
	pick := func(label, do string, l ...[2]string) string {
		return options(label, do, "?", l)
	}
	s := `<main><div data-tools-row role="toolbar" aria-label="Whiteboard">`
	if edit {
		colors := [][2]string{}
		for _, c := range chat.BoardColors {
			colors = append(colors, [2]string{c, strings.ToUpper(c[:1]) + c[1:]})
		}
		s += pick("Add", "add", [2]string{"note", "Note"}, [2]string{"box", "Box"}, [2]string{"ellipse", "Ellipse"}, [2]string{"diamond", "Diamond"}, [2]string{"text", "Text"}, [2]string{"area", "Area"}) +
			b("pen", "Draw", ` aria-pressed="false"`) + b("link", "Connect", ` aria-pressed="false"`) + b("edit", "Edit text", ` disabled`) + pick("Colour", "color", colors...) + b("copy", "Copy", ` disabled`) + b("ask", "Ask Glimmer", ` disabled`) + b("delete", "Delete", ` disabled`) + b("undo", "Undo", ` disabled`) + b("redo", "Redo", ` disabled`)
	}
	s += b("out", "−", ` aria-label="Zoom out"`) + `<span data-zoom></span>` + b("in", "+", ` aria-label="Zoom in"`) + b("fit", "Show all", "") + pick("Save as", "save", [2]string{"png", "Picture (PNG)"}, [2]string{"svg", "Drawing (SVG)"})
	return s + `<span data-said role="status"></span></div><div data-board></div><script type="application/json" id="board">` + strings.NewReplacer("<", `\u003c`, "&", `\u0026`).Replace(boardLines(text)) + `</script><noscript><ul>` + boardList(text) + `</ul></noscript></main>`
}

func boardList(text string) string {
	var b strings.Builder
	l, _ := chat.Board(text)
	for _, it := range l {
		if it.Text != "" {
			b.WriteString("<li>" + html.EscapeString(it.Text) + "</li>")
		}
	}
	return b.String()
}

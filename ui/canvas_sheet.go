//go:build !js || !wasm

package ui

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// Spreadsheets in a canvas: a table per sheet, and for the owner the tools to
// work on it (frame/sheet.js).

const sheetCSS = `[data-grid]{padding:.75rem 1.25rem 1.25rem}[data-tabs]{display:flex;flex-wrap:wrap;gap:.25rem;margin-bottom:.75rem}[data-tab]{font:inherit;color:var(--soft);background:none;border:0;border-bottom:3px solid transparent;padding:.4rem .8rem;min-height:2.75rem;cursor:pointer}[data-tab][aria-selected=true]{color:var(--fg);border-color:currentcolor}[data-tab]:focus-visible{outline:2px solid var(--fg)}` +
	`[data-sheet]{overflow:auto;max-width:100%;max-height:calc(100dvh - 14rem);min-height:12rem}[data-sheet] table{font:15px/1.4 system-ui,sans-serif;font-variant-numeric:tabular-nums;border-collapse:separate;border-spacing:0}[data-sheet] :is(td,th){border:0 solid light-dark(#C9D0CD,#3A4348);border-width:0 1px 1px 0;padding:.35em .6em;min-width:3.5rem;max-width:22rem;white-space:pre-wrap;overflow-wrap:break-word}[data-sheet] :is(th,thead td){color:var(--soft);font-weight:400;text-align:center;min-width:2rem;background:light-dark(#F1F4F2,#20262A);user-select:none}[data-sheet] thead :is(th,td){position:sticky;top:0;z-index:1;border-top-width:1px}[data-sheet] :is(tr>:first-child){position:sticky;left:0;border-left-width:1px}[data-sheet] thead tr>:first-child{z-index:2}` +
	`[data-sheet] td[data-n]{text-align:right}[data-sheet] td[data-b]{font-weight:700}[data-sheet] td[data-i]{font-style:italic}[data-sheet] td[data-a=left]{text-align:left}[data-sheet] td[data-a=center]{text-align:center}[data-sheet] td[data-a=right]{text-align:right}[data-sheet] td:focus{outline:2px solid var(--fg);outline-offset:-2px}[data-sheet] td[data-sel]{box-shadow:inset 0 0 0 99px light-dark(#2F5BEA2b,#8FA9F040)}[data-can] th{cursor:pointer}` +
	`[data-hint]{color:var(--soft);font-size:1rem;margin:.75rem 0 0}` +
	`[data-sheet] td[data-bo]{box-shadow:inset 0 0 0 1px currentcolor}[data-sheet] td[data-bo][data-sel]{box-shadow:inset 0 0 0 1px currentcolor,inset 0 0 0 99px light-dark(#2F5BEA2b,#8FA9F040)}[data-sheet] td[data-k]{text-align:center;vertical-align:middle;font-size:0;user-select:none}[data-sheet] td[data-k]::before{content:"";display:inline-block;box-sizing:border-box;width:18px;height:18px;border:2px solid;border-radius:4px;font:700 14px/14px system-ui,sans-serif;vertical-align:middle}[data-sheet] td[data-k=yes]::before{content:"✓";color:var(--bg);background:var(--fg);border-color:var(--fg)}[data-can] td[data-k]{cursor:pointer}[data-can] td[data-l]::after{content:"▾";float:right;margin-inline-start:.4em;color:var(--soft)}[data-sheet] td[data-ref]{outline:2px dashed light-dark(#2F5BEA,#8FA9F0);outline-offset:-2px}[data-hit]{outline:2px solid light-dark(#B45309,#FBBF24);outline-offset:-2px}` +
	`[data-grip]{position:absolute;inset:0 -1px 0 auto;width:9px;cursor:col-resize;touch-action:none}[data-grip]:hover,[data-grip][data-on]{background:light-dark(#2F5BEA,#8FA9F0)}` +
	`[data-list]{position:fixed;z-index:9;margin:0;padding:.25rem;list-style:none;min-width:8rem;max-width:20rem;max-height:16rem;overflow:auto;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;box-shadow:0 6px 24px #0003}[data-list] li{padding:.45rem .7rem;border-radius:4px;cursor:pointer;min-height:1.5rem}[data-list] li[aria-selected=true]{background:var(--fg);color:var(--bg)}` +
	`[data-find]{display:flex;flex-wrap:wrap;gap:.4rem;align-items:center;padding:.6rem 1.25rem 0}[data-find][hidden]{display:none}[data-find] :is(input,button){font:inherit;font-size:1rem;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:.2rem .65rem;min-height:2.5rem;box-sizing:border-box}[data-find] input{width:12rem;max-width:100%}[data-find] button{cursor:pointer}[data-find] :focus-visible{outline:2px solid var(--fg);outline-offset:2px}[data-find] output{color:var(--soft);min-width:5rem}` +
	`[data-sheet] [data-filter] :is(th,td){position:static}[data-filter] input{font:inherit;box-sizing:border-box;width:100%;min-width:3rem;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:4px;padding:.2em .4em}[data-charts]{display:flex;flex-wrap:wrap;gap:1rem;margin-top:1rem}[data-charts] figure{margin:0;background:none;max-width:34rem;flex:1 1 20rem}[data-charts] img{display:block;width:100%;border:1px solid var(--line);border-radius:6px;margin-bottom:.4rem}` + toolsCSS +
	`[data-can-tools] select{field-sizing:content}@media(max-width:40rem){[data-can-tools]{flex-wrap:nowrap;overflow-x:auto;padding-block:.6rem .4rem;scrollbar-width:thin}[data-can-tools]>*{flex:none}[data-can-tools] [data-said]:not(:empty){position:fixed;inset:auto auto .75rem .75rem;z-index:8;margin:0;padding:.35rem .7rem;min-width:0;background:var(--bg);border:1px solid var(--line);border-radius:6px}}`

// toolsCSS is the looks of a row of tools and of its questions.
const toolsCSS = `[data-tools-row]{display:flex;flex-wrap:wrap;gap:.25rem;align-items:center;padding:.6rem 1.25rem 0}[data-tools-row] :is(button,select),[data-charts] button{font:inherit;font-size:1rem;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:.2rem .65rem;min-height:2.5rem;cursor:pointer}[data-tools-row] :is(button,select):hover{background:light-dark(#0001,#fff2)}[data-tools-row] :is(button,select):focus-visible,[data-charts] button:focus-visible{outline:2px solid var(--fg);outline-offset:2px}[data-tools-row] button:disabled{opacity:.5;cursor:default}[data-tools-row] [hidden]{display:none}[data-tools-row] button[aria-pressed=true]{background:var(--fg);color:var(--bg)}[data-said]{color:var(--soft);font-size:1rem;margin-inline-start:.5rem;min-width:7rem;min-height:1.5em}dialog label{display:grid;gap:.25rem;margin:0 0 1rem}dialog :is(input,select){font:inherit;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:.35rem .6rem;min-height:2.5rem}`

// sheetTools is what the owner can do to the cells that are chosen.
var sheetTools = func() string {
	b := func(do, label string) string {
		return `<button type="button" data-do="` + do + `">` + label + `</button>`
	}
	pick := func(do, label string, l ...string) string {
		s := `<select data-do="` + do + `" aria-label="` + label + `"><option value="">` + label + `</option>`
		for i := 0; i < len(l); i += 2 {
			s += `<option value="` + html.EscapeString(l[i]) + `">` + l[i+1] + `</option>`
		}
		return s + `</select>`
	}
	return `<div data-tools-row data-can-tools role="toolbar" aria-label="Work on the sheet">` +
		b("undo", "Undo") + b("redo", "Redo") +
		b("bold", "<b>Bold</b>") + b("italic", "<i>Italic</i>") +
		pick("format", "Number format", "auto", "As typed", "#,##0", "1,234", "#,##0.00", "1,234.56", "$#,##0.00", "$1,234.56", "€#,##0.00", "€1,234.56", "0%", "12%", "0.0%", "12.3%") +
		pick("fill", "Fill", "none", "No fill", "#FDE68A", "Yellow", "#BBE5C3", "Green", "#BFD3FF", "Blue", "#F9C9C2", "Red", "#D9DEDC", "Grey") +
		pick("align", "Align", "left", "Left", "center", "Middle", "right", "Right", "wrap", "Wrap long text", "nowrap", "Don't wrap it") +
		pick("border", "Borders", "yes", "Around each cell", "no", "None") +
		pick("cells", "Rows and columns", "rows+", "Put a row above", "rows+after", "Put a row below", "cols+", "Put a column before", "cols+after", "Put a column after", "rows-", "Delete the rows", "cols-", "Delete the columns", "fill", "Fill down", "clear", "Clear the cells", "merge", "Make them one cell", "merge-", "Part them again", "width", "Set the column width…", "freeze1", "Keep the first row in view", "freeze", "Keep the rows above and columns before in view", "unfreeze", "Let all of it scroll") +
		pick("sort", "Sort", "asc", "A to Z, low to high", "desc", "Z to A, high to low") +
		b("sum", "Total") + b("filter", "Filter") + b("find", "Find") + b("chart", "Chart") + b("pivot", "Pivot") +
		pick("rules", "Rules", "when", "Colour the cells that…", "scale", "Colour scale", "list", "Choices from a list…", "check", "Boxes to tick", "rule-", "Take the rules off") +
		pick("sheets", "Sheets", "sheet+", "Add a sheet", "sheet=", "Rename this sheet", "sheet-", "Delete this sheet") + b("history", "Cell history") + b("source", "Refresh") + b("ask", "Ask Glimmer") + `<span data-said role="status"></span></div>`
}()

// cellNotes are the owner's and the model's open notes on cells.
func cellNotes(ctx context.Context, id string, owner bool) []map[string]string {
	out := []map[string]string{}
	if !owner {
		return out
	}
	l, _ := chatBackend.Store.Comments(ctx, id)
	for _, n := range l {
		if at, _, _ := strings.Cut(n.Quote, "\n"); !n.Done && chat.CellSpot.MatchString(at) {
			out = append(out, map[string]string{"at": at, "text": n.Text})
		}
	}
	return out
}

// sheetPage is the inside of a sheet's page.
func sheetPage(id, text string, owner bool) string {
	tools := `<div data-tools-row role="toolbar" aria-label="Look through the sheet"><button type="button" data-do="filter">Filter</button><button type="button" data-do="find">Find</button><span data-said role="status"></span></div>`
	if owner {
		tools = sheetTools
	}
	find := `<div data-find role="search" hidden><input name="find" aria-label="Find in this sheet" placeholder="Find" autocomplete="off"><button type="button" data-find-go="-1">Previous</button><button type="button" data-find-go="1">Next</button><output></output>`
	if owner {
		find += `<input name="with" aria-label="Replace with" placeholder="Replace with" autocomplete="off"><button type="button" data-replace="one">Replace</button><button type="button" data-replace="all">Replace all</button>`
	}
	return `<main>` + tools + find + `<button type="button" data-find-go="0">Close</button></div>` + sheetHTML(id, text, owner) + `</main>`
}

// sheetHTML is a table per sheet, with what its formulas come to. The
// owner's can be edited, and has some empty room. With no id it is a copy
// that stands on its own: no tabs, and charts drawn in place.
func sheetHTML(id, text string, owner bool) string {
	raw := chat.Sheets(text)
	vals := chat.Values(raw)
	esc := html.EscapeString
	var b strings.Builder
	b.WriteString(`<div data-grid`)
	if owner {
		b.WriteString(` data-can`)
	}
	b.WriteString(`>`)
	if len(raw) > 1 && id != "" {
		b.WriteString(`<div data-tabs role="tablist" aria-label="Sheets">`)
		for i, s := range raw {
			b.WriteString(`<button type="button" data-tab role="tab" id="tab` + strconv.Itoa(i) + `" aria-controls="sheet` + strconv.Itoa(i) + `" aria-selected="` + strconv.FormatBool(i == 0) + `" tabindex="` + map[bool]string{true: "0", false: "-1"}[i == 0] + `">` + esc(s.Name) + `</button>`)
		}
		b.WriteString(`</div>`)
	}
	for i, s := range raw {
		look := s.Look()
		look.Fill(vals, i)
		look.Apply(vals[i])
		shown := s.Shown(vals[i], look)
		cols, rows := 1, max(len(s.Rows), len(shown)) // a formula can fill cells past the last
		for _, r := range slices.Concat(s.Rows, shown) {
			cols = max(cols, len(r))
		}
		if owner {
			rows, cols = min(rows+5, max(rows, chat.MostRows)), cols+2
		}
		role := ` role="region" aria-label="` + esc(s.Name) + `"`
		if len(raw) > 1 {
			role = ` role="tabpanel" aria-labelledby="tab` + strconv.Itoa(i) + `"`
		}
		b.WriteString(`<div data-pane`)
		if i > 0 && id != "" {
			b.WriteString(` hidden`)
		}
		b.WriteString(`>`)
		if len(raw) > 1 && id == "" {
			b.WriteString(`<h3 id="tab` + strconv.Itoa(i) + `">` + esc(s.Name) + `</h3>`)
			role = ` role="region" aria-label="` + esc(s.Name) + `"`
		}
		b.WriteString(`<div data-sheet id="sheet` + strconv.Itoa(i) + `" data-name="` + esc(s.Name) + `" tabindex="0"` + sheetShape(s, look, owner && id != "") + role + `><table><thead><tr><td></td>`)
		for c := range cols {
			b.WriteString(`<th scope="col" data-col="` + strconv.Itoa(c) + `">` + column(c) + `</th>`)
		}
		b.WriteString(`</tr></thead><tbody>`)
		for r := range min(rows, chat.MostRows) {
			b.WriteString(`<tr><th scope="row" data-row="` + strconv.Itoa(r) + `">` + strconv.Itoa(r+1) + `</th>`)
			for c := range cols {
				f, v, raw := "", "", ""
				if r < len(s.Rows) && c < len(s.Rows[r]) {
					f = s.Rows[r][c]
				}
				if r < len(shown) && c < len(shown[r]) {
					v, raw = shown[r][c], vals[i].Rows[r][c]
				}
				down, over, under := look.Merged(r, c)
				b.WriteString(`<td`) // the script adds what every cell has, so that a long sheet stays small on the way
				if list, box := look.Options(r, c); list != nil {
					if owner {
						b.WriteString(` data-l="` + strconv.Itoa(look.ListAt(r, c)) + `"`)
					}
				} else if box && (strings.EqualFold(f, "TRUE") || strings.EqualFold(f, "FALSE") || f == "") {
					b.WriteString(map[bool]string{true: ` data-k="yes"`, false: ` data-k`}[strings.EqualFold(f, "TRUE")])
					v = map[bool]string{true: "☑", false: "☐"}[strings.EqualFold(f, "TRUE")]
				}
				if under {
					b.WriteString(` hidden`)
				} else if down > 1 || over > 1 {
					b.WriteString(` rowspan="` + strconv.Itoa(down) + `" colspan="` + strconv.Itoa(min(over, cols-c)) + `"`)
				}
				if owner && f != v {
					b.WriteString(` data-f="` + esc(f) + `"`)
				}
				if owner && raw != v {
					b.WriteString(` data-x="` + esc(raw) + `"`)
				}
				if _, err := strconv.ParseFloat(strings.Trim(strings.ReplaceAll(v, ",", ""), "$€£% "), 64); err == nil {
					b.WriteString(` data-n`)
				}
				if st, ok := look.Cells[[2]int{r, c}]; ok {
					if st.Bold {
						b.WriteString(` data-b`)
					}
					if st.Italic {
						b.WriteString(` data-i`)
					}
					if st.Wrap {
						b.WriteString(` data-wr`)
					}
					if st.Border {
						b.WriteString(` data-bo`)
					}
					for k, v := range map[string]string{"a": st.Align, "bg": chat.Hex(st.Fill), "fg": chat.Hex(st.Color)} {
						if v != "" {
							b.WriteString(` data-` + k + `="` + esc(v) + `"`)
						}
					}
				}
				b.WriteString(`>` + esc(v) + `</td>`)
			}
			b.WriteString(`</tr>`)
		}
		b.WriteString(`</tbody></table></div>`)
		if n := len(s.Rows); n > chat.MostRows {
			b.WriteString(`<p data-more>These are the first ` + strconv.Itoa(chat.MostRows) + ` rows of ` + strconv.Itoa(n) + `. A copy as Excel or CSV has them all.</p>`)
		}
		if len(look.Charts) > 0 {
			b.WriteString(`<div data-charts>`)
			for n, ch := range look.Charts {
				d := ch.Draw(vals[i])
				b.WriteString(`<figure>`)
				if id == "" {
					b.WriteString(chartFigure(d.Source))
				} else if d.Error != "" {
					b.WriteString(`<p>The chart of ` + esc(ch.Range) + ` can't be drawn: ` + esc(d.Error) + `</p>`)
				} else {
					b.WriteString(`<img src="` + CanvasPath + id + `/chart/` + strconv.Itoa(i) + `.` + strconv.Itoa(n) + `.svg?of=` + chat.Sum(d.Source) + `" alt="` + esc("Chart: "+strings.TrimSpace(d.Title+" "+ch.Range)) + `" width="720" height="420">`)
				}
				if owner {
					b.WriteString(`<button type="button" data-unchart="` + strconv.Itoa(ch.Line) + `">Remove this chart</button>`)
				}
				b.WriteString(`</figure>`)
			}
			b.WriteString(`</div>`)
		}
		b.WriteString(`</div>`)
	}
	if owner && id != "" {
		b.WriteString(`<p data-hint>Choose a cell to change it, or drag over several. One that starts with = is a formula.</p>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// sheetShape is what the script needs to lay a sheet out: how wide its
// columns are, what stays in view, and the lists to choose from.
func sheetShape(s chat.Sheet, l chat.SheetLook, edit bool) string {
	out := ""
	put := func(k string, v any) {
		b, _ := json.Marshal(v)
		out += ` data-` + k + `="` + html.EscapeString(string(b)) + `"`
	}
	if len(l.Widths) > 0 {
		put("widths", l.Widths)
	}
	if r, c := l.Frozen(); r+c > 0 {
		put("frozen", []int{r, c})
	}
	if v, ok := s.Source(); ok && edit {
		put("source", v)
	}
	if lists := l.Lists(); len(lists) > 0 {
		put("lists", lists)
	}
	return out
}

func column(c int) string {
	s := ""
	for c++; c > 0; c = (c - 1) / 26 {
		s = string(rune('A'+(c-1)%26)) + s
	}
	return s
}

// serveSheetChart draws a chart of a sheet: which is its sheet and its place
// there, such as 0.1.svg.
func serveSheetChart(w http.ResponseWriter, r *http.Request, text, which string) {
	x, y, _ := strings.Cut(strings.TrimSuffix(which, ".svg"), ".")
	i, err := strconv.Atoi(x)
	n, err2 := strconv.Atoi(y)
	l := chat.Sheets(text)
	if err != nil || err2 != nil || i < 0 || i >= len(l) || n < 0 {
		http.NotFound(w, r)
		return
	}
	charts := l[i].Look().Charts
	if n >= len(charts) {
		http.NotFound(w, r)
		return
	}
	d := charts[n].Draw(chat.Values(l)[i])
	if d.Error != "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	_, _ = io.WriteString(w, d.SVG())
}

// editSheet makes a change to a sheet, for its owner, and answers with the
// tables as they are then.
// cellHistory answers with what a cell has held.
func cellHistory(w http.ResponseWriter, r *http.Request, a chat.Canvas) {
	num := func(k string) int {
		n, err := strconv.Atoi(r.URL.Query().Get(k))
		if err != nil {
			return -1
		}
		return n
	}
	l, err := chatBackend.Store.CellHistory(r.Context(), a.ID, num("sheet"), num("row"), num("col"))
	if err != nil {
		failJSON(w, http.StatusNotFound, "there is no such cell")
		return
	}
	out := []map[string]any{}
	for _, v := range l {
		who := "Glimmer"
		if v.Owner {
			who = "You"
		}
		out = append(out, map[string]any{"n": v.N, "who": who, "at": v.At.UnixMilli(), "text": v.Text, "where": v.Where})
	}
	answerJSON(w, http.StatusOK, out)
}

func editSheet(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	editCanvas(w, r, a, owner, "sheet", func(in chat.SheetEdit) chat.CanvasEdit { return chat.CanvasEdit{Sheet: &in} }, func(_ chat.SheetEdit, d chat.CanvasSaved) string { return sheetHTML(a.ID, d.Text, true) })
}

//go:build !js || !wasm

package ui

import (
	"encoding/json"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/chat"
)

const copyCSS = `section{margin:0 0 2rem}section>h2{font:italic 1.05rem/1.4 Garamond,Georgia,serif;color:var(--soft);margin:0 0 .3em}section[data-who=me]{border-left:3px solid var(--line);padding-left:1rem}[data-files]{display:flex;flex-wrap:wrap;gap:.6rem;margin:0 0 .6rem;padding:0;list-style:none}[data-files] img{max-height:14rem;border-radius:6px;display:block}[data-files] li{color:var(--soft);font-style:italic}[data-chart] svg{display:block;width:100%;height:auto;border-radius:6px}figure[data-chart]{background:none}[data-said]{white-space:pre-wrap;margin:0}[data-canvas]{margin:2.5rem 0 0;border-top:1px solid var(--line);padding-top:1.2rem}[data-canvas]>h2{margin-top:0}[data-sources]{font-size:.95rem;color:var(--soft)}@media print{body{background:#fff;color:#111;font-size:11pt}main{max-width:none;padding:0}pre{white-space:pre-wrap}section,figure,table{break-inside:auto}figure[data-md=code]{background:none;color:#111;border:1px solid #bbb}h2,h3{break-after:avoid}}`

// copyHTML draws a copy of a conversation. base is where its files are; live
// is where its web pages are, or "" to only name them.
func copyHTML(v chat.Copied, base, live string) string {
	var b strings.Builder
	esc := html.EscapeString
	md := func(text string, src []chat.Source) string {
		return strings.ReplaceAll(chat.HTML(text, src), `="`+chat.FilePrefix, `="`+base)
	}
	files := func(fs []chat.CopiedFile) {
		if len(fs) == 0 {
			return
		}
		b.WriteString(`<ul data-files>`)
		for _, f := range fs {
			if f.Image {
				b.WriteString(`<li><a href="` + esc(base+f.ID) + `"><img src="` + esc(base+f.ID) + `" alt="` + esc(f.Name) + `" loading="lazy"></a></li>`)
			} else {
				b.WriteString(`<li>` + esc(f.Name) + `</li>`)
			}
		}
		b.WriteString(`</ul>`)
	}
	for _, t := range v.Turns {
		if t.Mine {
			b.WriteString(`<section data-who="me"><h2>Earl</h2>`)
		} else {
			b.WriteString(`<section><h2>Glimmer</h2>`)
		}
		if t.Quote != "" {
			for _, q := range strings.Split(t.Quote, quoteGap) {
				b.WriteString(`<blockquote>` + esc(q) + `</blockquote>`)
			}
		}
		files(t.Files)
		for _, p := range t.Parts {
			switch {
			case p.Text != "" && t.Mine:
				b.WriteString(`<p data-said>` + esc(p.Text) + `</p>`)
			case p.Text != "":
				b.WriteString(md(p.Text, t.Sources))
			case p.Chart != "":
				b.WriteString(chartFigure(p.Chart))
			case p.File != nil:
				files([]chat.CopiedFile{*p.File})
			default:
				if a, ok := v.Canvas(p.Canvas); ok {
					b.WriteString(`<p><a href="#canvas-` + esc(a.ID) + `">` + esc(a.Title) + `</a></p>`)
				}
			}
		}
		if len(t.Sources) > 0 {
			b.WriteString(`<ol data-sources>`)
			for _, s := range t.Sources {
				b.WriteString(`<li value="` + strconv.Itoa(s.N) + `"><a href="` + esc(chat.SafeURL(s.URL)) + `" target="_blank" rel="noopener noreferrer">` + esc(s.Title) + `</a> ` + esc(s.Site()) + `</li>`)
			}
			b.WriteString(`</ol>`)
		}
		b.WriteString(`</section>`)
	}
	for _, a := range v.Canvases {
		b.WriteString(`<section data-canvas id="canvas-` + esc(a.ID) + `"><h2>` + esc(a.Title) + `</h2>`)
		switch {
		case a.Kind == "code":
			b.WriteString(chat.CodeHTML(a.Lang, a.Content))
		case a.Kind == "sheet":
			b.WriteString(sheetHTML("", a.Content, false))
		case a.Kind == "slides":
			b.WriteString(strings.NewReplacer(` data-deck`, ` data-deck data-plain`).Replace(deckHTML(a.Content, a.Sources, base, false, false)))
		case !boxedKind(a.Kind):
			b.WriteString(md(a.Content, a.Sources))
		case live != "":
			b.WriteString(`<iframe src="` + esc(live+a.ID) + `" title="` + esc(a.Title) + `" ` + sandboxAttr + ` loading="lazy"></iframe>`)
		default:
			b.WriteString(`<p>` + docKind(a.Kind) + `. Open it in the chat to see it.</p>`)
		}
		b.WriteString(`</section>`)
	}
	return b.String()
}

func chartFigure(src string) string {
	c := blog.ParseChart(src)
	if c.Error != "" {
		return chat.CodeHTML("chart", src)
	}
	return `<figure data-chart>` + c.SVG() + `</figure>`
}

// serveCopy answers under a shared chat's address.
func serveCopy(w http.ResponseWriter, r *http.Request, s chat.Share, what string) {
	var v chat.Copied
	if json.Unmarshal([]byte(s.Snapshot), &v) != nil {
		http.NotFound(w, r)
		return
	}
	base := "/share/" + s.Token
	kind, id, _ := strings.Cut(what, "/")
	switch kind {
	case "":
		plainPage{Title: s.Title, By: "Shared by Earl Cameron, " + s.Created.Format("2 January 2006"), Body: copyHTML(v, base+"/file/", base+"/page/"), CSS: copyCSS, Mode: siteMode(r), Foot: shareFoot}.write(w)
	case "file":
		f, err := chatBackend.Store.File(r.Context(), id)
		if err != nil || !f.Image || !v.Has(id) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", f.Mime)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeFile(w, r, chatBackend.Store.Blob(f))
	case "page":
		a, ok := v.Canvas(id)
		if !ok || !boxedKind(a.Kind) {
			http.NotFound(w, r)
			return
		}
		serveBoxed(w, r, a.Kind, a.Lang, a.Content, "")
	default:
		http.NotFound(w, r)
	}
}

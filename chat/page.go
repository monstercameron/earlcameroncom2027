//go:build !js || !wasm

package chat

import (
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"
)

// Pages the model writes can use a few libraries, which this site serves
// itself (public/lib): a page can't load anything from elsewhere. Models know
// them by their CDN addresses and package names, so those work too, both in
// script tags and in imports. Components and modules are compiled by esbuild,
// which is Go and runs in this process.

// LibPath is where the libraries are.
const LibPath = "/canvas/lib/2/"

type lib struct {
	file   string
	global string   // what the script defines
	needs  []string // files that go first
	match  *regexp.Regexp
}

// libs, the more particular ones first.
var libs = []lib{
	{"react-dom.js", "ReactDOM", []string{"react.js"}, regexp.MustCompile(`\breact-dom\b`)},
	{"lucide-react.js", "LucideReact", []string{"react.js"}, regexp.MustCompile(`\blucide-react\b`)},
	{"lucide.js", "lucide", nil, regexp.MustCompile(`\blucide\b`)},
	{"recharts.js", "Recharts", []string{"react.js", "react-dom.js", "prop-types.js"}, regexp.MustCompile(`(?i)\brecharts\b`)},
	{"prop-types.js", "PropTypes", nil, regexp.MustCompile(`\bprop-types\b`)},
	{"react.js", "React", nil, regexp.MustCompile(`\breact\b`)},
	{"d3.js", "d3", nil, regexp.MustCompile(`\bd3(\b|js\b|@|-)`)},
	{"chart.js", "Chart", nil, regexp.MustCompile(`(?i)\bchart(\.umd)?(\.min)?\.js\b`)},
	{"papaparse.js", "Papa", nil, regexp.MustCompile(`(?i)\bpapaparse\b`)},
	{"math.js", "math", nil, regexp.MustCompile(`(?i)\bmath(\.?js)?\b`)},
	{"lodash.js", "_", nil, regexp.MustCompile(`\blodash\b`)},
	{"mermaid.js", "mermaid", nil, regexp.MustCompile(`\bmermaid\b`)},
	{"vega-embed.js", "vegaEmbed", []string{"vega.js", "vega-lite.js"}, regexp.MustCompile(`\bvega-embed\b`)},
	{"vega-lite.js", "vegaLite", []string{"vega.js"}, regexp.MustCompile(`\bvega-lite\b`)},
	{"vega.js", "vega", nil, regexp.MustCompile(`\bvega\b`)},
	{"three.js", "THREE", nil, regexp.MustCompile(`\bthree(\.js)?\b|\bthreejs\b`)},
	{"tailwind.js", "tailwind", nil, regexp.MustCompile(`\btailwindcss\b`)},
	{"tone.js", "Tone", nil, regexp.MustCompile(`(?i)\btone(\.js)?\b`)},
	{"plotly.js", "Plotly", nil, regexp.MustCompile(`(?i)\bplotly\b`)},
	{"xlsx.js", "XLSX", nil, regexp.MustCompile(`\bxlsx\b|\bsheetjs\b`)},
}

// findLib is the library an address or a package name means.
func findLib(name string) *lib {
	for i, l := range libs {
		if l.match.MatchString(name) {
			return &libs[i]
		}
	}
	return nil
}

func addLibs(have []string, l *lib) []string {
	for _, f := range append(slices.Clone(l.needs), l.file) {
		if !slices.Contains(have, f) {
			have = append(have, f)
		}
	}
	return have
}

func scriptTags(files []string) string {
	s := ""
	for _, f := range files {
		s += `<script crossorigin src="` + LibPath + f + `"></script>` // with CORS, so that errors in it can be read
	}
	return s
}

// compile turns a module, which may hold JSX and TypeScript, into a script
// that finds its imports in the page. What the module exports becomes the
// global with the given name. It returns the libraries it imports.
func compile(code, global string) (js string, uses []string, err error) {
	var mu sync.Mutex
	r := api.Build(api.BuildOptions{
		Stdin:       &api.StdinOptions{Contents: code, Sourcefile: "page.tsx", Loader: api.LoaderTSX},
		Bundle:      true,
		Write:       false,
		Format:      api.FormatIIFE,
		GlobalName:  global,
		JSXFactory:  "React.createElement",
		JSXFragment: "React.Fragment",
		Target:      api.ES2022,
		LogLevel:    api.LogLevelSilent,
		Plugins: []api.Plugin{{Name: "libs", Setup: func(b api.PluginBuild) {
			b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
				return api.OnResolveResult{Path: a.Path, Namespace: "lib"}, nil
			})
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "lib"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
				l := findLib(a.Path)
				if l == nil {
					return api.OnLoadResult{}, errors.New("“" + a.Path + "” isn't one of the libraries a page can use. They are: " + LibNames())
				}
				mu.Lock()
				uses = addLibs(uses, l)
				mu.Unlock()
				js := "module.exports = window." + l.global
				return api.OnLoadResult{Contents: &js, Loader: api.LoaderJS}, nil
			})
		}}},
	})
	if len(r.Errors) > 0 {
		e := r.Errors[0]
		msg := e.Text
		if e.Location != nil {
			msg += " (line " + itoa(e.Location.Line) + ": " + strings.TrimSpace(e.Location.LineText) + ")"
		}
		return "", nil, errors.New(msg)
	}
	if strings.Contains(code, "React.") || strings.Contains(string(r.OutputFiles[0].Contents), "React.createElement") {
		uses = addLibs(uses, findLib("react"))
	}
	// "</script>" in a string would end the script it is put in.
	return strings.ReplaceAll(string(r.OutputFiles[0].Contents), "</script", `<\/script`), uses, nil
}

// LibNames lists the libraries, for the model.
func LibNames() string {
	return "react, react-dom, recharts, lucide-react, d3, chart.js, plotly, three (its addons OrbitControls, TransformControls, STLExporter, OBJExporter, GLTFExporter, STLLoader, OBJLoader, GLTFLoader, RoundedBoxGeometry, RoomEnvironment and mergeGeometries are on THREE too), mermaid, vega, vega-lite, vega-embed, papaparse, xlsx, mathjs, lodash, tone, tailwindcss"
}

var (
	scriptEl = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	srcAttr  = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']?([^"'\s>]+)`)
	typeAttr = regexp.MustCompile(`(?i)\btype\s*=\s*["']?([^"'\s>]+)`)
)

// failed reports a page that can't be compiled the way a page reports its
// other errors, and says so in the page.
func failed(err error) string {
	b, _ := json.Marshal(err.Error())
	return `<script>reportError(new Error(` + string(b) + `));addEventListener("DOMContentLoaded",()=>{const p=document.createElement("p");p.style.cssText="font:16px system-ui;padding:1rem";p.textContent="This page couldn't start: "+` + string(b) + `;document.body.prepend(p)})</script>`
}

// pageProblem says why a page can't be compiled, or "".
func pageProblem(kind, src string) string {
	if m := failedWith.FindStringSubmatch(Runnable(kind, src)); m != nil {
		var s string
		_ = json.Unmarshal([]byte(m[1]), &s)
		return s
	}
	return ""
}

var failedWith = regexp.MustCompile(`<script>reportError\(new Error\(("(?:[^"\\]|\\.)*")\)\)`)

// Runnable is what a canvas's web page runs as: its libraries come from this
// site and its modules are compiled.
func Runnable(kind, src string) string {
	switch kind {
	case "react":
		return component(src)
	case "js", "ts":
		return console(src)
	}
	var have []string
	return scriptEl.ReplaceAllStringFunc(src, func(tag string) string {
		m := scriptEl.FindStringSubmatch(tag)
		attrs, body := m[1], m[2]
		if a := srcAttr.FindStringSubmatch(attrs); a != nil {
			if strings.HasPrefix(a[1], "data:") || strings.HasPrefix(a[1], "blob:") {
				return tag
			}
			if strings.Contains(a[1], "babel") {
				return "" // the server does its work
			}
			if strings.Contains(a[1], "glimmer-app") {
				return kitNow()
			}
			if strings.Contains(a[1], "glimmer-part") {
				before := len(have)
				have = addLibs(have, findLib("three"))
				return scriptTags(have[before:]) + partKit
			}
			l := findLib(a[1])
			if l == nil {
				return failed(errors.New("the page can't load " + a[1] + "; the libraries it can use are " + LibNames()))
			}
			before := len(have)
			have = addLibs(have, l)
			return scriptTags(have[before:])
		}
		t := typeAttr.FindStringSubmatch(attrs)
		if t == nil {
			return tag
		}
		switch strings.ToLower(t[1]) {
		case "importmap":
			return ""
		case "module", "text/babel", "text/jsx", "text/typescript", "text/tsx":
			js, uses, err := compile(body, "")
			if err != nil {
				return failed(err)
			}
			before := len(have)
			for _, u := range uses {
				if !slices.Contains(have, u) {
					have = append(have, u)
				}
			}
			// A module runs once the page is there.
			return scriptTags(have[before:]) + `<script>(()=>{const run=()=>{` + js + `};document.readyState==="loading"?addEventListener("DOMContentLoaded",run):run()})()</script>`
		}
		return tag
	})
}

// component is a page around one React component.
func component(src string) string {
	const top = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;font-family:system-ui,sans-serif}</style>`
	js, uses, err := compile(src, "__page")
	if err != nil {
		return top + failed(err) + `</head><body></body></html>`
	}
	uses = addLibs(uses, findLib("react-dom"))
	if strings.Contains(src, "className") {
		uses = addLibs(uses, findLib("tailwindcss"))
	}
	return top + scriptTags(uses) + `</head><body><div id="root"></div><script>` + js +
		`;(()=>{const C=__page.default||Object.values(__page).find(v=>typeof v==="function");if(!C)throw new Error("The component needs a default export");ReactDOM.createRoot(document.getElementById("root")).render(React.createElement(C))})()</script></body></html>`
}

// console is a page that runs a program and shows what it prints. One that
// uses neither the page nor a library runs apart from it, so that an endless
// loop can be stopped.
func console(src string) string {
	const top = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Program</title><style>:root{color-scheme:light dark}body{margin:0;padding:.75rem;font:14px/1.6 ui-monospace,Consolas,monospace}pre{margin:0;white-space:pre-wrap;overflow-wrap:anywhere}.bad{color:light-dark(#A32318,#FF9B8C)}#say{font-family:system-ui;opacity:.75;margin:.5rem 0 0}button{font:14px system-ui;min-height:32px;padding:.2rem .8rem}</style>`
	js, uses, err := compile(src, "")
	if err != nil {
		return top + failed(err) + `</head><body></body></html>`
	}
	code, _ := json.Marshal(js)
	apart := "true"
	if len(uses) > 0 || usesPage.MatchString(src) {
		apart = "false"
	}
	return top + scriptTags(uses) + `</head><body><pre id="out" role="log"></pre><p id="say" role="status"></p><script>
const out=document.getElementById("out"),say=document.getElementById("say");let lines=0;
const show=(s,bad)=>{if(++lines>5000)return;const e=document.createElement("span");e.textContent=s+"\n";if(bad)e.className="bad";out.append(e)};
const shim='const __s=v=>typeof v==="string"?v:v instanceof Error?v.stack||String(v):(()=>{try{return JSON.stringify(v,(k,x)=>typeof x==="bigint"?x+"n":x instanceof Map||x instanceof Set?[...x]:x,1)??String(v)}catch{return String(v)}})();';
const code=` + strings.ReplaceAll(string(code), "</", `<\/`) + `;
if(` + apart + `){const w=new Worker(URL.createObjectURL(new Blob([shim+'for(const k of["log","info","debug","warn","error","table"])console[k]=(...a)=>postMessage({s:a.map(__s).join(" "),bad:k==="error"});addEventListener("unhandledrejection",e=>postMessage({s:__s(e.reason),bad:true}));'+code+';postMessage({end:1})'],{type:"text/javascript"})));
const b=document.createElement("button");b.textContent="Stop";b.onclick=()=>{w.terminate();b.remove();say.textContent="Stopped."};document.body.append(b);
w.onmessage=e=>e.data.end?(b.remove(),say.textContent=lines?"Finished.":"Finished. It printed nothing."):show(e.data.s,e.data.bad);w.onerror=e=>{e.preventDefault();b.remove();show(e.message+(e.lineno?" (line "+e.lineno+")":""),true)}}
else{const f=new Function(shim+'return __s')();for(const k of["log","info","warn","error","table"])console[k]=(...a)=>show(a.map(f).join(" "),k==="error");addEventListener("error",e=>show(e.message,true));const s=document.createElement("script");s.textContent=code;document.body.append(s)}
</script></body></html>`
}

var usesPage = regexp.MustCompile(`\b(document|window|localStorage|alert|prompt|confirm|requestAnimationFrame)\b`)

// Drawing is a page that draws one Mermaid diagram or Vega-Lite chart.
func Drawing(lang, src string) string {
	b, _ := json.Marshal(src) // with <, > and & escaped
	head := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>` + html.EscapeString(lang) + `</title>`
	if lang == "mermaid" {
		return head + scriptTags([]string{"mermaid.js"}) + `</head><body><div id="out"></div><script>glimmer.draw("mermaid",` + string(b) + `)</script></body></html>`
	}
	return head + scriptTags([]string{"vega.js", "vega-lite.js", "vega-embed.js"}) + `</head><body><div id="out"></div><script>glimmer.draw("vega",` + string(b) + `)</script></body></html>`
}

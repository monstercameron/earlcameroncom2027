//go:build !js || !wasm

package chat

import (
	_ "embed"
	"errors"
	"html"
	"regexp"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
	xhtml "golang.org/x/net/html"
)

// An app is a small page the model puts in its reply: a calculator, a form, a
// checklist. It is a canvas of kind html that loads the kit (kit/app.js and
// kit/app.css), which gives it the site's looks and works out its fields.

//go:embed kit/app.js
var appJS string

//go:embed kit/app.css
var appCSS string

// appTag is how an app's page asks for the kit.
const appTag = `<script src="glimmer-app.js"></script>`

var appKit = `<style>` + appCSS + `</style><script>` + kitComment.ReplaceAllString(appJS, "") + `</script>`

var kitComment = regexp.MustCompile(`(?m)^\s*//.*\n|^\s+`)

// IsApp reports whether a page is an app.
func IsApp(kind, page string) bool { return kind == "html" && strings.Contains(page, appTag) }

var (
	headEl = regexp.MustCompile(`(?i)<head\b[^>]*>`)
	htmlEl = regexp.MustCompile(`(?i)<html\b[^>]*>`)
	langOK = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)
)

// AppPage is the page around what the model wrote for an app's body. A whole
// page is taken too.
func AppPage(title, lang, body string) string {
	body = strings.TrimSpace(body)
	if strings.Contains(body, appTag) {
		return body
	}
	if at := headEl.FindStringIndex(body); at != nil {
		return body[:at[1]] + appTag + body[at[1]:]
	}
	if at := htmlEl.FindStringIndex(body); at != nil {
		return body[:at[1]] + "<head>" + appTag + "</head>" + body[at[1]:]
	}
	if !langOK.MatchString(lang) {
		lang = "en"
	}
	return `<!doctype html>
<html lang="` + lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(title) + `</title>` + appTag + `</head>
<body><main>
` + body + `
</main></body></html>
`
}

// appProblem is the first thing in an app that can't work, or "".
func appProblem(page string) string {
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return ""
	}
	fields, sums, scripts, problem := 0, 0, 0, ""
	for n := range doc.Descendants() {
		if n.Type != xhtml.ElementNode || problem != "" {
			continue
		}
		at := map[string]string{}
		for _, a := range n.Attr {
			at[a.Key] = a.Val
		}
		switch n.Data {
		case "input", "select", "textarea":
			if at["name"] != "" {
				fields++
			}
		case "script":
			if n.FirstChild != nil && at["type"] == "" && at["src"] == "" {
				scripts++
				if err := parses(n.FirstChild.Data); err != nil {
					problem = "a script has a mistake: " + err.Error()
				}
			}
		}
		for _, k := range []string{"data-value", "data-show", "data-max"} {
			if v, ok := at[k]; ok {
				sums++
				if err := parses("(" + v + "\n)"); err != nil {
					problem = k + `="` + v + `" isn't an expression: ` + err.Error()
				}
			}
		}
	}
	if problem == "" && sums > 0 && fields == 0 && scripts == 0 {
		problem = "its outputs have no fields to work from; give each input a name"
	}
	return problem
}

func parses(js string) error {
	r := api.Transform(js, api.TransformOptions{Loader: api.LoaderJS, LogLevel: api.LogLevelSilent})
	if len(r.Errors) == 0 {
		return nil
	}
	e := r.Errors[0]
	if e.Location != nil {
		return errors.New(e.Text + " (" + clip(strings.TrimSpace(e.Location.LineText), 120) + ")")
	}
	return errors.New(e.Text)
}

// appAbout tells the model how to write one.
const appAbout = "Put a small working app in your reply, for the owner to use there and then: a calculator, converter, form, checklist, planner, timer, tracker, score keeper, game, or an explanation with controls to play with. " +
	"Use it when they ask for a tool, when they will want to change the numbers and look again, or when trying something out teaches more than reading. Don't use it for what a sentence or a table answers. " +
	"html is what goes in the body. The page already matches this site in light and dark, so write plain HTML and no CSS of your own beyond layout it lacks. Put each input in its <label>, and a set of checkboxes or radio buttons in a <fieldset> with a <legend>. Classes: grid (columns that wrap), row, card, stat (a label and a large <output>), big, soft, good, warn, bad, keys (a keypad), done; class main or type submit makes a filled button, quiet a plain one. A splash of colour comes from one of the classes emerald, yellow, cobalt, red and plum on a section, card, li, row or button: give each group or kind its own and keep to it, two to four in an app. Colours for text are var(--fg), --soft, --accent, --good, --warn, --bad; --line and --faint are for borders and fills only. The title is shown under the app, so don't repeat it. " +
	"Fields work things out without a script: " +
	`<label>Bill <input name="bill" type="number" min="0" step="0.01" value="60"></label> <p class="stat">Each pays <output name="each" data-value="bill * (1 + tip / 100) / people" data-format="money:EUR"></output></p>. ` +
	"data-value is a JavaScript expression over the names of the fields and of other outputs, with Math's functions, round(x, places), sum(...), mean(...), days(from, to), today() and pmt(rate per period, periods, amount). data-format is money:EUR (or money:name of a field), percent (of a fraction), number:2, int, date, duration (seconds). data-show=\"expression\" shows an element only while it is true; meter, progress and inputs take data-value too. " +
	"What is entered is kept for next time by itself; give the starting values with value, checked and selected. " +
	`<form data-send="Trip details"> with a submit button sends its labelled answers to you as the owner's next message: use it to gather several things at once that ask_reader is too small for. ` +
	"For more, add a script at the end: app.change(v => …) runs with the values now and after every change; const s = app.keep({items: []}, s => draw(s)) is an object that lasts, and app.save() keeps it and draws again; app.format(value, format); app.colors. Put what people typed on the page with textContent. " +
	"It is a document too: change it with edit_document, which also shows you what the owner has entered, and everything write_document says about html pages holds, such as the libraries, glimmer.ask and a database. Afterwards say in a sentence or two what it does or assumes; don't describe the controls."

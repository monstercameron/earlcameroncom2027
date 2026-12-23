package ui

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Colours for code while it is being typed. The server colours what is only
// read (blog/code.go), with a lexer for every language; this one is small
// and quick, and marks the same classes: k keyword, t type, f function, s
// string, n number, c comment, m meta, g tag, a attribute, h heading.

// codeWays is how a language writes its parts.
type codeWays struct {
	line   []string // begin a comment that ends with the line
	block  bool     // has /* comments */
	quotes string   // around strings that end with the line, at the latest
	long   []string // around strings that can have many lines
	words  string   // keywords, between spaces
	anyWay bool     // in small letters or capitals
}

var codeLangs = map[string]*codeWays{
	"go":   {[]string{"//"}, true, `"'`, []string{"`"}, " break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var ", false},
	"js":   {[]string{"//"}, true, `"'`, []string{"`"}, " abstract any as async await boolean break case catch class const continue debugger declare default delete do else enum export extends finally for from function get if implements import in instanceof interface is keyof let namespace new number of private protected public readonly return satisfies set static string super switch this throw try type typeof undefined unknown var void while with yield ", false},
	"py":   {[]string{"#"}, false, `"'`, []string{`"""`, "'''"}, " and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return try while with yield self ", false},
	"c":    {[]string{"//"}, true, `"'`, []string{`"""`}, " abstract and as async auto await base bool boolean break byte case catch char class const constexpr continue crate data default defer delete do double dyn else enum explicit export extends extern final finally float fn for friend from fun func get goto guard if impl implements import in init inline int interface internal is let long loop match mod move mut namespace native new object operator out override package private protected protocol pub public ref return sealed self set short signed sizeof static string struct super switch template this throw throws trait try type typedef typename union unsafe unsigned use using val var virtual void volatile when where while yield ", false},
	"sh":   {[]string{"#"}, false, ``, []string{`"`, "'"}, " if then else elif fi for while until do done case esac in function return exit export local readonly set unset source echo cd test ", false},
	"rb":   {[]string{"#"}, false, `"'`, nil, " alias and begin break case class def defined? do else elsif end ensure for if in module next nil not or redo rescue retry return self super then undef unless until when while yield require attr_accessor attr_reader ", false},
	"sql":  {[]string{"--"}, true, `"'`, nil, " add all alter and any as asc begin between by case cast check column commit constraint create cross default delete desc distinct drop else end exists except foreign from full group having if in index inner insert intersect into is join key left like limit not null offset on or order outer over partition primary references replace returning right rollback select set table then union unique update using values view when where with integer text real blob varchar boolean date timestamp numeric ", true},
	"lua":  {[]string{"--"}, false, `"'`, nil, " and break do else elseif end false for function goto if in local nil not or repeat return then true until while ", false},
	"yaml": {[]string{"#"}, false, `"'`, nil, " ", false},
	"flow": {[]string{"%%"}, false, `"`, nil, " graph flowchart sequenceDiagram classDiagram stateDiagram stateDiagram-v2 erDiagram gantt pie mindmap timeline journey gitGraph subgraph end participant actor loop alt else opt par and rect note over of right left direction class classDef style title section state as activate deactivate ", false},
}

func codeWaysOf(lang string) (*codeWays, string) {
	switch strings.ToLower(lang) {
	case "go", "golang":
		return codeLangs["go"], ""
	case "js", "javascript", "mjs", "ts", "typescript", "node":
		return codeLangs["js"], ""
	case "jsx", "tsx", "react":
		return codeLangs["js"], "jsx"
	case "py", "python":
		return codeLangs["py"], ""
	case "rust", "rs", "c", "h", "cpp", "c++", "csharp", "cs", "java", "kotlin", "kt", "swift", "php", "scala", "dart", "zig":
		return codeLangs["c"], ""
	case "bash", "sh", "shell", "zsh", "dockerfile", "makefile", "ini", "r":
		return codeLangs["sh"], ""
	case "ruby", "rb":
		return codeLangs["rb"], ""
	case "sql", "sqlite":
		return codeLangs["sql"], ""
	case "lua":
		return codeLangs["lua"], ""
	case "yaml", "yml", "toml":
		return codeLangs["yaml"], "keys"
	case "json", "vega-lite":
		return codeLangs["yaml"], "json"
	case "mermaid":
		return codeLangs["flow"], ""
	case "html", "svg", "xml":
		return nil, "html"
	case "css":
		return nil, "css"
	case "markdown", "md":
		return nil, "md"
	}
	return nil, ""
}

type tinter struct {
	src string
	b   strings.Builder
}

func (t *tinter) put(class string, from, to int) {
	if from >= to {
		return
	}
	s := html.EscapeString(t.src[from:to])
	if class == "" {
		t.b.WriteString(s)
		return
	}
	t.b.WriteString(`<span data-t="` + class + `">` + s + `</span>`)
}

// tint is code as HTML, with colours.
func tint(lang, src string) string {
	t := &tinter{src: src}
	if len(src) > 200_000 { // colouring it at every key would take too long
		return html.EscapeString(src)
	}
	switch g, mode := codeWaysOf(lang); mode {
	case "html":
		t.html()
	case "css":
		t.css(0, len(src))
	case "md":
		t.md()
	default:
		if g == nil {
			return html.EscapeString(src)
		}
		t.code(g, mode, 0, len(src))
	}
	return t.b.String()
}

func wordy(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (t *tinter) word(i, end int) int {
	for i < end {
		r, n := utf8.DecodeRuneInString(t.src[i:end])
		if !wordy(r) {
			break
		}
		i += n
	}
	return i
}

// until is the end of the first mark after i, or end.
func (t *tinter) until(mark string, i, end int) int {
	if i >= end {
		return end
	}
	if j := strings.Index(t.src[i:end], mark); j >= 0 {
		return i + j + len(mark)
	}
	return end
}

func (t *tinter) lineEnd(i, end int) int {
	if j := strings.IndexByte(t.src[i:end], '\n'); j >= 0 {
		return i + j
	}
	return end
}

// quoted is the end of a string that begins at i.
func (t *tinter) quoted(q string, i, end int, lines bool) int {
	for i += len(q); i < end; i++ {
		switch {
		case t.src[i] == '\\':
			i++
		case strings.HasPrefix(t.src[i:end], q):
			return i + len(q)
		case t.src[i] == '\n' && !lines:
			return i
		}
	}
	return end
}

func (t *tinter) next(i, end int) byte { // the first after spaces
	for ; i < end; i++ {
		if t.src[i] != ' ' && t.src[i] != '\t' {
			return t.src[i]
		}
	}
	return 0
}

func (t *tinter) code(g *codeWays, mode string, i, end int) {
	last := i
	flush := func() { t.put("", last, i) }
	mark := func(class string, to int) {
		flush()
		t.put(class, i, to)
		i, last = to, to
	}
	before := byte(0) // the last that wasn't a space
next:
	for i < end {
		s, ch := t.src[i:end], t.src[i]
		for _, l := range g.line {
			if strings.HasPrefix(s, l) && (l != "#" || i == 0 || strings.IndexByte(" \t\n;", t.src[i-1]) >= 0) {
				mark("c", t.lineEnd(i, end))
				continue next
			}
		}
		if g.block && strings.HasPrefix(s, "/*") {
			mark("c", t.until("*/", i+2, end))
			continue
		}
		for _, q := range g.long {
			if strings.HasPrefix(s, q) {
				mark("s", t.quoted(q, i, end, true))
				before = '"'
				continue next
			}
		}
		switch {
		case strings.IndexByte(g.quotes, ch) >= 0:
			to := t.quoted(string(ch), i, end, false)
			class := "s"
			if mode == "json" && t.next(to, end) == ':' {
				class = "a"
			}
			mark(class, to)
			before = '"'
		case mode == "jsx" && ch == '<' && i+1 < end && (t.src[i+1] == '/' || (before == 0 || strings.IndexByte("(>{,=?:&|};[n", before) >= 0) && (t.src[i+1] == '>' || unicode.IsLetter(rune(t.src[i+1])))):
			to := i + 1
			if t.src[to] == '/' {
				to++
			}
			for to < end && (wordy(rune(t.src[to])) || t.src[to] == '.' || t.src[to] == '-') {
				to++
			}
			mark("g", to)
			before = 'x'
		case ch >= '0' && ch <= '9':
			to := i
			for to < end && (wordy(rune(t.src[to])) || t.src[to] == '.' && to+1 < end && t.src[to+1] >= '0' && t.src[to+1] <= '9') {
				to++
			}
			mark("n", to)
			before = '0'
		case ch == '@' && t.word(i+1, end) > i+1:
			mark("m", t.word(i+1, end))
		case ch == '#' && (g == codeLangs["c"]) && (before == 0 || i > 0 && t.src[i-1] == '\n'):
			mark("m", t.word(i+1, end))
		case wordy(rune(ch)) || ch >= utf8.RuneSelf:
			to := t.word(i, end)
			if to == i { // a sign outside ASCII
				_, n := utf8.DecodeRuneInString(s)
				i += n
				continue
			}
			if mode == "keys" {
				for to < end && t.src[to] == '-' {
					to = t.word(to+1, end)
				}
			}
			w := t.src[i:to]
			if g.anyWay {
				w = strings.ToLower(w)
			}
			follows := t.next(to, end)
			before = 'x'
			switch {
			case w == "true" || w == "false" || w == "null" || w == "nil" || w == "None" || w == "True" || w == "False" || w == "undefined" || w == "iota":
				mark("n", to)
			case mode == "keys" && (follows == ':' || follows == '='):
				mark("a", to)
			case strings.Contains(g.words, " "+w+" ") && !strings.HasSuffix(t.src[:i], "."):
				if w == "return" || w == "yield" || w == "default" {
					before = 'n'
				}
				mark("k", to)
			case follows == '(':
				mark("f", to)
			case g != codeLangs["sh"] && w[0] >= 'A' && w[0] <= 'Z':
				mark("t", to)
			default:
				i = to
			}
		default:
			if ch != ' ' && ch != '\t' && ch != '\n' {
				before = ch
			}
			i++
		}
	}
	flush()
}

func (t *tinter) html() {
	end, i, last := len(t.src), 0, 0
	mark := func(class string, to int) {
		t.put("", last, i)
		t.put(class, i, to)
		i, last = to, to
	}
	low := strings.ToLower(t.src)
	for i < end {
		s := t.src[i:]
		switch {
		case strings.HasPrefix(s, "<!--"):
			mark("c", t.until("-->", i+4, end))
		case strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?"):
			mark("m", t.until(">", i, end))
		case s[0] == '<' && len(s) > 1 && (s[1] == '/' || unicode.IsLetter(rune(s[1]))):
			to := i + 1
			for to < end && strings.IndexByte(" \t\n>", t.src[to]) < 0 && (t.src[to] != '/' || to == i+1) {
				to++
			}
			name := strings.Trim(low[i:to], "</")
			opens := s[1] != '/'
			mark("g", to)
			for i < end && t.src[i] != '>' {
				switch ch := t.src[i]; {
				case ch == '"' || ch == '\'':
					mark("s", t.until(string(ch), i+1, end))
				case strings.IndexByte(" \t\n=/", ch) >= 0:
					i++
				default:
					to := i
					for to < end && strings.IndexByte(" \t\n=/>", t.src[to]) < 0 {
						to++
					}
					class := "a"
					if t.src[i-1] == '=' {
						class = "s"
					}
					mark(class, to)
				}
			}
			if i < end {
				mark("g", i+1)
			}
			if opens && (name == "script" || name == "style") {
				to := end
				if j := strings.Index(low[i:], "</"+name); j >= 0 {
					to = i + j
				}
				if name == "style" {
					t.css(i, to)
				} else {
					t.code(codeLangs["js"], "jsx", i, to)
				}
				i, last = to, to
			}
		case s[0] == '&' && strings.IndexByte(s[:min(len(s), 12)], ';') > 1:
			mark("n", t.until(";", i, end))
		default:
			i++
		}
	}
	t.put("", last, end)
}

func (t *tinter) css(i, end int) {
	last, deep := i, 0
	mark := func(class string, to int) {
		t.put("", last, i)
		t.put(class, i, to)
		i, last = to, to
	}
	value := false
	for i < end {
		ch := t.src[i]
		switch {
		case strings.HasPrefix(t.src[i:end], "/*"):
			mark("c", t.until("*/", i+2, end))
		case ch == '"' || ch == '\'':
			mark("s", t.quoted(string(ch), i, end, false))
		case ch == '@':
			mark("m", t.word(i+1, end))
		case ch == '{' || ch == '}' || ch == ';':
			deep += map[byte]int{'{': 1, '}': -1}[ch]
			value = false
			i++
		case ch == ':' && deep > 0:
			value = true
			i++
		case value && (ch == '#' || ch >= '0' && ch <= '9'):
			to := i + 1
			for to < end && (wordy(rune(t.src[to])) || t.src[to] == '.' || t.src[to] == '%') {
				to++
			}
			mark("n", to)
		case ch == '-' || ch == '.' || ch == '#' || wordy(rune(ch)):
			to := i + 1
			for to < end && (wordy(rune(t.src[to])) || t.src[to] == '-') {
				to++
			}
			switch {
			case value && t.next(to, end) == '(':
				mark("f", to)
			case value:
				i = to
			case deep > 0 && t.next(to, end) == ':' && ch != '.' && ch != '#':
				mark("a", to)
			default:
				mark("g", to)
			}
		default:
			i++
		}
	}
	t.put("", last, end)
}

func (t *tinter) md() {
	fence := ""
	for _, l := range strings.SplitAfter(t.src, "\n") {
		at := strings.TrimLeft(l, " ")
		class := ""
		switch {
		case fence != "":
			class = "s"
			if strings.HasPrefix(at, fence) {
				fence = ""
			}
		case strings.HasPrefix(at, "```") || strings.HasPrefix(at, "~~~"):
			fence, class = at[:3], "s"
		case strings.HasPrefix(at, "#"):
			class = "h"
		case strings.HasPrefix(at, "@@") || strings.TrimSpace(at) == "---":
			class = "m"
		case strings.HasPrefix(at, "> "):
			class = "c"
		}
		if class != "" {
			t.b.WriteString(`<span data-t="` + class + `">` + html.EscapeString(l) + `</span>`)
			continue
		}
		t.b.WriteString(html.EscapeString(l))
	}
}

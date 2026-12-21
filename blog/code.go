//go:build !js || !wasm

package blog

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Code is a fenced code block, highlighted on the server. A fence names its
// language and may mark lines and name a file:
//
//	```go {3,5-7} title="main.go"
//
// Highlighting gives each token one of a few classes (see class), so the
// page colours them from its own palette and no inline styles are needed.
type Code struct {
	Lang   string    // the language as written, lower case; "" for plain text
	Label  string    // its display name, such as "Go"; "" when unknown
	Title  string    // a file name or caption from title="…"
	Text   string    // the code itself, for Copy
	Lines  [][]Token // the code, line by line
	Marked []int     // one-based line numbers to mark
}

// Token is a run of code with its class: k keyword, t type, f function,
// s string, n number or constant, c comment, m meta (preprocessor,
// decorator), g tag, a attribute, i inserted, d deleted, h heading, or ""
// for plain text.
type Token struct{ Class, Text string }

// MaxCodeLines caps a block; the rest is cut, not highlighted.
const MaxCodeLines = 2000

var (
	fenceTitle = regexp.MustCompile(`title="([^"]*)"`)
	fenceLines = regexp.MustCompile(`\{([0-9,\s-]+)\}`)
)

// HighlightCode tokenises code written in a fence with the given info
// string.
func HighlightCode(info, text string) Code {
	text = strings.TrimRight(text, "\n")
	if lines := strings.Split(text, "\n"); len(lines) > MaxCodeLines {
		text = strings.Join(lines[:MaxCodeLines], "\n")
	}
	c := Code{Text: text}
	if m := fenceTitle.FindStringSubmatch(info); m != nil {
		c.Title = strings.TrimSpace(m[1])
		info = strings.Replace(info, m[0], "", 1)
	}
	if m := fenceLines.FindStringSubmatch(info); m != nil {
		c.Marked = lineRanges(m[1])
		info = strings.Replace(info, m[0], "", 1)
	}
	if f := strings.Fields(info); len(f) > 0 {
		c.Lang = strings.ToLower(f[0])
	}
	var lexer chroma.Lexer
	if c.Lang != "" && c.Lang != "text" && c.Lang != "plain" {
		lexer = lexers.Get(c.Lang)
	}
	if lexer == nil {
		c.Lines = plainLines(text)
		return c
	}
	c.Label = displayName(c.Lang, lexer.Config().Name)
	it, err := chroma.Coalesce(lexer).Tokenise(nil, text)
	if err != nil {
		c.Lines = plainLines(text)
		return c
	}
	line := []Token{}
	add := func(class, s string) {
		if s == "" {
			return
		}
		if n := len(line); n > 0 && line[n-1].Class == class {
			line[n-1].Text += s
			return
		}
		line = append(line, Token{Class: class, Text: s})
	}
	for _, tok := range it.Tokens() {
		class := tokenClass(tok.Type)
		parts := strings.Split(tok.Value, "\n")
		for i, p := range parts {
			if i > 0 {
				c.Lines = append(c.Lines, line)
				line = []Token{}
			}
			add(class, p)
		}
	}
	c.Lines = append(c.Lines, line)
	// Lexers end with the final newline we trimmed; drop an empty last line.
	if n := len(c.Lines); n > 1 && len(c.Lines[n-1]) == 0 && !strings.HasSuffix(text, "\n") {
		c.Lines = c.Lines[:n-1]
	}
	return c
}

func plainLines(text string) [][]Token {
	var out [][]Token
	for _, l := range strings.Split(text, "\n") {
		if l == "" {
			out = append(out, []Token{})
		} else {
			out = append(out, []Token{{Text: l}})
		}
	}
	return out
}

// displayName is how the header names a language: chroma's name, with the
// common short spellings people know better.
func displayName(lang, name string) string {
	switch lang {
	case "sh", "bash", "shell", "zsh":
		return "Shell"
	case "console", "shell-session":
		return "Terminal"
	case "js", "javascript", "mjs":
		return "JavaScript"
	case "ts", "typescript":
		return "TypeScript"
	case "tsx":
		return "TSX"
	case "jsx":
		return "JSX"
	case "py", "python":
		return "Python"
	case "rs", "rust":
		return "Rust"
	case "yml", "yaml":
		return "YAML"
	case "cs", "csharp", "c#":
		return "C#"
	case "cpp", "c++":
		return "C++"
	case "dockerfile", "docker":
		return "Dockerfile"
	case "md", "markdown":
		return "Markdown"
	}
	return name
}

func tokenClass(t chroma.TokenType) string {
	switch {
	case t == chroma.CommentPreproc || t == chroma.CommentPreprocFile || t == chroma.NameDecorator || t == chroma.CommentHashbang:
		return "m"
	case t.InCategory(chroma.Comment):
		return "c"
	case t == chroma.KeywordType:
		return "t"
	case t == chroma.KeywordConstant:
		return "n"
	case t.InCategory(chroma.Keyword) || t == chroma.OperatorWord:
		return "k"
	case t.InSubCategory(chroma.LiteralString):
		return "s"
	case t.InSubCategory(chroma.LiteralNumber) || t == chroma.NameConstant:
		return "n"
	case t.InCategory(chroma.Literal):
		return "s"
	case t == chroma.NameFunction || t == chroma.NameFunctionMagic:
		return "f"
	case t == chroma.NameClass || t == chroma.NameBuiltin || t == chroma.NameBuiltinPseudo || t == chroma.NameException:
		return "t"
	case t == chroma.NameTag:
		return "g"
	case t == chroma.NameAttribute:
		return "a"
	case t == chroma.GenericInserted:
		return "i"
	case t == chroma.GenericDeleted:
		return "d"
	case t == chroma.GenericHeading || t == chroma.GenericSubheading || t == chroma.GenericPrompt:
		return "h"
	}
	return ""
}

// lineRanges reads "3,5-7" as [3 5 6 7].
func lineRanges(s string) []int {
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		a, b, isRange := strings.Cut(part, "-")
		from, err := strconv.Atoi(strings.TrimSpace(a))
		if err != nil || from < 1 {
			continue
		}
		to := from
		if isRange {
			if to, err = strconv.Atoi(strings.TrimSpace(b)); err != nil || to < from {
				continue
			}
		}
		for n := from; n <= to && n <= MaxCodeLines; n++ {
			out = append(out, n)
		}
	}
	return out
}

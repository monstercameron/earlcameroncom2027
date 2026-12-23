//go:build !js || !wasm

package chat

import (
	"encoding/json"
	"strings"
)

// Partial reads the text values of a JSON object that is still being
// written: the last one may be unfinished. It lets the page show a document
// while the model writes it, and saves one that was cut off.
func Partial(raw string) map[string]string {
	out := map[string]string{}
	s := strings.TrimLeft(raw, " \t\r\n")
	if !strings.HasPrefix(s, "{") {
		return out
	}
	s = s[1:]
	for {
		s = strings.TrimLeft(s, " \t\r\n,")
		if !strings.HasPrefix(s, `"`) {
			return out
		}
		key, rest, whole := jsonString(s)
		rest = strings.TrimLeft(rest, " \t\r\n")
		if !whole || !strings.HasPrefix(rest, ":") {
			return out
		}
		s = strings.TrimLeft(rest[1:], " \t\r\n")
		if strings.HasPrefix(s, `"`) {
			var v string
			v, s, whole = jsonString(s)
			out[key] = v
			if !whole {
				return out
			}
			continue
		}
		// A number, a list or an object: step over it.
		depth, i := 0, 0
		for i < len(s) {
			switch s[i] {
			case '"':
				_, rest, whole := jsonString(s[i:])
				if !whole {
					return out
				}
				i = len(s) - len(rest)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			if depth < 0 || depth == 0 && s[i] == ',' {
				break
			}
			i++
		}
		if i >= len(s) {
			return out
		}
		s = s[i:]
	}
}

// jsonString decodes the string s starts with, as far as it goes.
func jsonString(s string) (v, rest string, whole bool) {
	end := 1
	for end < len(s) && s[end] != '"' {
		if s[end] == '\\' {
			end++
		}
		end++
	}
	if end < len(s) {
		if json.Unmarshal([]byte(s[:end+1]), &v) != nil {
			return "", s[end+1:], true
		}
		return v, s[end+1:], true
	}
	// Unfinished: an escape at the end may be cut in half.
	for cut := len(s); cut > 0 && cut > len(s)-13; cut-- {
		if json.Unmarshal([]byte(s[:cut]+`"`), &v) == nil {
			return strings.TrimRight(v, "\uFFFD"), "", false
		}
	}
	return "", "", false
}

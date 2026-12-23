//go:build !js || !wasm

package chat

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// asText reads data as text and gives it in UTF-8. Older Windows programs
// save in UTF-16 or in the Windows letters of western Europe.
func asText(data []byte) ([]byte, bool) {
	if utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
		return data, true
	}
	order := unicode.Endianness(unicode.LittleEndian)
	wide := bytes.HasPrefix(data, []byte{0xff, 0xfe})
	if bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		order, wide = unicode.BigEndian, true
	}
	if !wide && len(data) >= 8 && len(data)%2 == 0 { // without the mark, half of a western text is zeros
		head := data[:min(len(data), 4096)&^1]
		var zeros [2]int
		for i, c := range head {
			if c == 0 {
				zeros[i%2]++
			}
		}
		half := len(head) / 2
		if zeros[1] > half*8/10 && zeros[0] == 0 {
			wide = true
		} else if zeros[0] > half*8/10 && zeros[1] == 0 {
			order, wide = unicode.BigEndian, true
		}
	}
	if wide {
		out, err := unicode.UTF16(order, unicode.UseBOM).NewDecoder().Bytes(data)
		return out, err == nil && plainText(out)
	}
	high := 0
	for _, c := range data {
		switch c {
		case 0x81, 0x8d, 0x8f, 0x90, 0x9d: // not letters there
			return nil, false
		}
		if c >= 0x80 {
			high++
		}
	}
	if high*5 > len(data)*2 {
		return nil, false
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(data)
	return out, err == nil && plainText(out)
}

// plainText tells whether there are no signs in it that no text has.
func plainText(b []byte) bool {
	for _, r := range string(b) {
		if r < ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\f' && r != 0x1b || r == utf8.RuneError {
			return false
		}
	}
	return true
}

var (
	commaNumber = regexp.MustCompile(`^\s*-?(\d+|\d{1,3}(\.\d{3})+),\d+\s*$`)
	pointNumber = regexp.MustCompile(`\d\.\d+$|,\d{3},\d{3}|,\d{3}\.\d`)
)

// plainNumbers writes 1.234,5 as 1234.5, in a table that has its numbers so.
func plainNumbers(rows [][]string) {
	for _, row := range rows {
		for _, v := range row {
			if v = strings.TrimSpace(v); pointNumber.MatchString(v) && !commaNumber.MatchString(v) && !strings.Contains(v, " ") && strings.Trim(v, "-0123456789.,") == "" && strings.Count(v, ".") == 1 && !strings.Contains(v, ",") {
				return // it has points in its numbers already
			}
		}
	}
	for _, row := range rows {
		for i, v := range row {
			if commaNumber.MatchString(v) {
				row[i] = strings.Replace(strings.ReplaceAll(strings.TrimSpace(v), ".", ""), ",", ".", 1)
			}
		}
	}
}

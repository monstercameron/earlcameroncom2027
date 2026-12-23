//go:build !js || !wasm

package chat

import (
	"bytes"
	"encoding/binary"
	"image"
	"strings"

	_ "github.com/gen2brain/heic" // the pictures iPhones take
)

// orientation is how a JPEG's camera was held, from 1 (upright) to 8, as in
// its Exif data. Redrawing a picture drops that, so it is turned first.
func orientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(b) && b[i] == 0xFF && b[i+1] != 0xDA; {
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if end := i + 2 + n; b[i+1] == 0xE1 && n > 16 && end <= len(b) && bytes.HasPrefix(b[i+4:], []byte("Exif\x00\x00")) {
			t := b[i+10 : end]
			var o binary.ByteOrder = binary.BigEndian
			if t[0] == 'I' {
				o = binary.LittleEndian
			}
			if len(t) < 10 {
				return 1
			}
			at := int(o.Uint32(t[4:]))
			if at < 0 || at+2 > len(t) {
				return 1
			}
			for k := range int(o.Uint16(t[at:])) {
				e := at + 2 + k*12
				if e+12 > len(t) {
					return 1
				}
				if o.Uint16(t[e:]) == 0x0112 {
					if v := int(o.Uint16(t[e+8:])); v >= 1 && v <= 8 {
						return v
					}
				}
			}
			return 1
		}
		i += 2 + n
	}
	return 1
}

// upright turns a picture that was taken with the camera held as o says.
func upright(im *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return im
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	size := image.Rect(0, 0, w, h)
	if o >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	out := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			to := [9][2]int{2: {w - 1 - x, y}, 3: {w - 1 - x, h - 1 - y}, 4: {x, h - 1 - y}, 5: {y, x}, 6: {h - 1 - y, x}, 7: {h - 1 - y, w - 1 - x}, 8: {y, w - 1 - x}}[o]
			copy(out.Pix[out.PixOffset(to[0], to[1]):][:4], im.Pix[im.PixOffset(x, y):][:4])
		}
	}
	return out
}

// rtfText is the words of a Rich Text file.
func rtfText(src string) string {
	var out strings.Builder
	type state struct {
		skip bool
		uc   int // characters that stand in for each \u
	}
	now, stack := state{uc: 1}, []state(nil)
	drop, high := 0, rune(0)
	put := func(s string) {
		if now.skip {
			return
		}
		out.WriteString(s)
	}
	for i := 0; i < len(src); {
		switch ch := src[i]; ch {
		case '{':
			stack = append(stack, now)
			i++
		case '}':
			if len(stack) > 0 {
				now, stack = stack[len(stack)-1], stack[:len(stack)-1]
			}
			i++
		case '\r', '\n':
			i++
		case '\\':
			i++
			if i >= len(src) {
				break
			}
			if c := src[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
				i++
				switch c {
				case '\'':
					if i+2 <= len(src) {
						var v byte
						for _, d := range []byte(strings.ToLower(src[i : i+2])) {
							v = v<<4 | (d-'0')&0xF
							if d >= 'a' {
								v = v&0xF0 | (d - 'a' + 10)
							}
						}
						i += 2
						if drop > 0 {
							drop--
						} else {
							put(string(cp1252(v)))
						}
					}
				case '~':
					put(" ")
				case '*':
					now.skip = true
				case '\n', '\r':
					put("\n")
				case '\\', '{', '}':
					put(string(c))
				}
				continue
			}
			from := i
			for i < len(src) && (src[i] >= 'a' && src[i] <= 'z' || src[i] >= 'A' && src[i] <= 'Z') {
				i++
			}
			word, n, neg, given := src[from:i], 0, false, false
			if i < len(src) && src[i] == '-' {
				neg = true
				i++
			}
			for i < len(src) && src[i] >= '0' && src[i] <= '9' && n < 1<<24 {
				n, given = n*10+int(src[i]-'0'), true
				i++
			}
			if neg {
				n = -n
			}
			if i < len(src) && src[i] == ' ' {
				i++
			}
			switch word {
			case "fonttbl", "colortbl", "stylesheet", "info", "pict", "header", "footer", "generator", "themedata", "datastore", "listtable", "listoverridetable", "xmlnstbl", "fldinst", "object":
				now.skip = true
			case "par", "line", "sect", "page":
				put("\n")
			case "row":
				put("\n")
			case "cell":
				put(" | ")
			case "tab":
				put("\t")
			case "bullet":
				put("•")
			case "emdash":
				put("—")
			case "endash":
				put("–")
			case "lquote":
				put("‘")
			case "rquote":
				put("’")
			case "ldblquote":
				put("“")
			case "rdblquote":
				put("”")
			case "uc":
				if given {
					now.uc = n
				}
			case "bin":
				i = min(len(src), i+max(n, 0))
			case "u":
				if n < 0 {
					n += 65536
				}
				r := rune(n)
				switch {
				case r >= 0xD800 && r < 0xDC00:
					high = r
				case r >= 0xDC00 && r < 0xE000 && high != 0:
					put(string((high-0xD800)<<10 + (r - 0xDC00) + 0x10000))
					high = 0
				default:
					put(string(r))
				}
				drop = now.uc
			}
		default:
			i++
			if drop > 0 {
				drop--
			} else if !now.skip {
				out.WriteRune(cp1252(ch))
			}
		}
	}
	return strings.TrimSpace(out.String())
}

// cp1252 is a character of the code page Windows files use.
func cp1252(b byte) rune {
	if b >= 0x80 && b < 0xA0 {
		return []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")[b-0x80]
	}
	return rune(b)
}

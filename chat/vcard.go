//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// People come from other phonebooks and go to them as vCards.

// ReadCards reads the people in a .vcf file.
func ReadCards(src string) []cards.Entry {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	var rows []string
	for _, l := range strings.Split(src, "\n") { // a line that begins with a space goes on from the one before
		n := len(rows)
		switch {
		case n > 0 && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")):
			rows[n-1] += l[1:]
		case n > 0 && strings.HasSuffix(rows[n-1], "=") && strings.Contains(strings.ToUpper(rows[n-1]), "QUOTED-PRINTABLE"):
			rows[n-1] = strings.TrimSuffix(rows[n-1], "=") + l
		default:
			rows = append(rows, l)
		}
	}
	var out []cards.Entry
	var e *cards.Entry
	names := map[string]string{} // what a group of lines is called
	groups := map[string]int{}
	for _, l := range rows {
		head, val, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		params := strings.Split(head, ";")
		key := strings.ToUpper(params[0])
		group, bare, grouped := strings.Cut(key, ".")
		if grouped {
			key = bare
		}
		if strings.Contains(strings.ToUpper(head), "QUOTED-PRINTABLE") {
			if b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(val))); err == nil && utf8.Valid(b) {
				val = string(b)
			}
		}
		if key == "BEGIN" && strings.EqualFold(strings.TrimSpace(val), "VCARD") {
			e, names, groups = &cards.Entry{Kind: cards.KindPerson}, map[string]string{}, map[string]int{}
			continue
		}
		if e == nil {
			continue
		}
		plainVal := unescapeCard(val)
		var label string
		for _, p := range params[1:] {
			k, v, ok := strings.Cut(p, "=")
			if !ok {
				k, v = "TYPE", p
			}
			if strings.EqualFold(k, "TYPE") {
				for _, t := range strings.Split(strings.ToLower(strings.Trim(v, `"`)), ",") {
					if !slices.Contains([]string{"pref", "internet", "voice", "x400"}, t) && label == "" {
						label = map[string]string{"cell": "mobile"}[t]
						if label == "" {
							label = t
						}
					}
				}
			}
		}
		add := func(to *[]cards.Line) {
			if plainVal = strings.TrimPrefix(strings.TrimPrefix(plainVal, "tel:"), "mailto:"); strings.TrimSpace(plainVal) != "" {
				*to = append(*to, cards.Line{Label: label, Value: plainVal})
			}
		}
		switch key {
		case "FN":
			e.Title = plainVal
		case "N":
			if e.Title == "" {
				p := cardParts(val)
				for len(p) < 5 {
					p = append(p, "")
				}
				e.Title = strings.Join(strings.Fields(strings.Join([]string{p[3], p[1], p[2], p[0], p[4]}, " ")), " ")
			}
		case "TEL":
			add(&e.Phones)
			if grouped && len(e.Phones) > 0 {
				groups[group] = len(e.Phones)
			}
		case "EMAIL":
			add(&e.Emails)
			if grouped {
				groups[group] = -len(e.Emails)
			}
		case "X-ABLABEL":
			names[group] = strings.Trim(plainVal, "_$!<>")
		case "ADR":
			var l []string
			for _, v := range cardParts(val) {
				if v = strings.TrimSpace(v); v != "" {
					l = append(l, strings.ReplaceAll(v, "\n", ", "))
				}
			}
			if e.Where == "" {
				e.Where = strings.Join(l, ", ")
			}
		case "ORG", "TITLE":
			if s := strings.TrimSpace(strings.Join(cardParts(val), ", ")); strings.Trim(s, ", ") != "" {
				if e.Work != "" {
					e.Work += ", "
				}
				e.Work += strings.Trim(s, ", ")
			}
		case "BDAY":
			e.Birthday = cardDay(val)
		case "NOTE":
			e.Text = plainVal
		case "CATEGORIES":
			for _, t := range strings.Split(val, ",") {
				if t = unescapeCard(t); !strings.EqualFold(t, "myContacts") {
					e.Tags = append(e.Tags, t)
				}
			}
		case "END":
			for g, name := range names {
				if i := groups[g]; i > 0 {
					e.Phones[i-1].Label = name
				} else if i < 0 {
					e.Emails[-i-1].Label = name
				}
			}
			if e.Title == "" {
				if len(e.Emails) > 0 {
					e.Title = e.Emails[0].Value
				} else if e.Work != "" {
					e.Title = e.Work
				}
			}
			if e.Fit() == nil {
				out = append(out, *e)
			}
			e = nil
		}
	}
	return out
}

// cardParts splits a value at its semicolons.
func cardParts(s string) []string {
	var out []string
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			b.WriteString(s[i : i+2])
			i++
		} else if s[i] == ';' {
			out = append(out, unescapeCard(b.String()))
			b.Reset()
		} else {
			b.WriteByte(s[i])
		}
	}
	return append(out, unescapeCard(b.String()))
}

var unescapeCard = strings.NewReplacer(`\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";", `\:`, ":", `\\`, `\`).Replace

// cardDay reads 1984-03-14, 19840314, --0314 and --03-14, with or without a
// time.
func cardDay(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "T")
	year := !strings.HasPrefix(s, "--")
	if s = strings.ReplaceAll(s, "-", ""); year && len(s) == 8 {
		if s[:4] == "1604" { // what Apple writes for none
			return s[4:6] + "-" + s[6:]
		}
		return s[:4] + "-" + s[4:6] + "-" + s[6:]
	} else if !year && len(s) == 4 {
		return s[:2] + "-" + s[2:]
	}
	return ""
}

// WriteCards is people as a .vcf file.
func WriteCards(l []cards.Entry) string {
	esc := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r", "", "\n", `\n`).Replace
	var b strings.Builder
	line := func(s string) {
		for len(s) > 74 {
			n := 74
			for !utf8.RuneStart(s[n]) {
				n--
			}
			b.WriteString(s[:n] + "\r\n")
			s = " " + s[n:]
		}
		b.WriteString(s + "\r\n")
	}
	group := 0
	put := func(key string, v cards.Line) {
		switch {
		case v.Label == "":
			line(key + ":" + esc(v.Value))
		case v.Label == "mobile":
			line(key + ";TYPE=cell:" + esc(v.Value))
		case slices.Contains([]string{"home", "work", "main", "fax", "other"}, v.Label):
			line(key + ";TYPE=" + v.Label + ":" + esc(v.Value))
		default: // a name of the owner's own
			group++
			item := "item" + itoa(group) + "."
			line(item + key + ":" + esc(v.Value))
			line(item + "X-ABLabel:" + esc(v.Label))
		}
	}
	for _, e := range l {
		line("BEGIN:VCARD")
		line("VERSION:3.0")
		line("UID:" + e.ID)
		line("FN:" + esc(e.Title))
		first, last := e.Title, ""
		if i := strings.LastIndex(e.Title, " "); i > 0 {
			first, last = e.Title[:i], e.Title[i+1:]
		}
		line("N:" + esc(last) + ";" + esc(first) + ";;;")
		for _, p := range e.Phones {
			put("TEL", p)
		}
		for _, p := range e.Emails {
			put("EMAIL", p)
		}
		if e.Where != "" {
			line("ADR:;;" + esc(e.Where) + ";;;;")
		}
		if e.Work != "" {
			line("ORG:" + esc(e.Work))
		}
		switch len(e.Birthday) {
		case 10:
			line("BDAY:" + e.Birthday)
		case 5:
			line("BDAY:1604-" + e.Birthday)
		}
		if e.Text != "" {
			line("NOTE:" + esc(e.Text))
		}
		if len(e.Tags) > 0 {
			var t []string
			for _, v := range e.Tags {
				t = append(t, esc(v))
			}
			line("CATEGORIES:" + strings.Join(t, ","))
		}
		line("END:VCARD")
	}
	return b.String()
}

// AddCards puts the people of a .vcf file in the notebook. Those who are
// there already, by name and a number or address they share, are left alone.
func (c *Chat) AddCards(ctx context.Context, src string) (added, had int, err error) {
	l := ReadCards(src)
	if len(l) == 0 {
		return 0, 0, errors.New("there are no contacts in that file; export them as a vCard, which ends in .vcf")
	}
	if len(l) > 10_000 {
		return 0, 0, errors.New("at most 10,000 contacts at once")
	}
	have, err := c.Store.Entries(ctx, EntryFilter{Kinds: []string{cards.KindPerson}, Most: 50_000})
	if err != nil {
		return 0, 0, err
	}
	known := map[string]bool{}
	marks := func(e cards.Entry) (out []string) {
		name := folded(e.Title)
		for _, v := range slices.Concat(e.Phones, e.Emails) {
			out = append(out, name+"\x00"+folded(strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(v.Value)))
		}
		if len(out) == 0 {
			out = []string{name}
		}
		return out
	}
	for _, e := range have {
		for _, m := range marks(e) {
			known[m] = true
		}
	}
	for _, e := range l {
		if slices.ContainsFunc(marks(e), func(m string) bool { return known[m] }) {
			had++
			continue
		}
		if _, err := c.SaveEntry(ctx, e); err != nil {
			return added, had, err
		}
		for _, m := range marks(e) {
			known[m] = true
		}
		added++
	}
	return added, had, nil
}

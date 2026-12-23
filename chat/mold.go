//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The owner's own PowerPoint file as a mold for slides: its masters, layouts,
// pictures and typefaces stay, and Glimmer's slides take the place of those
// that are in it.

// Mold is such a file.
type Mold struct {
	parts   map[string][]byte
	layouts []moldLayout
	frame   pptFrame
	notes   string // its notes master, if it has one
	numbers bool   // its own slides have numbers
}

type moldLayout struct {
	path, kind    string // kind is title, secHead, obj, titleOnly and so on
	title, sub    string // the placeholders, as they are written on a slide
	body, number  string
	where         area4
	onlyOneInside bool
}

type area4 struct{ x, y, w, h int }

// pptFrame is where a slide's text goes, and how big the slide is.
type pptFrame struct {
	area4
	wide, high int
	mold       *Mold
	tag        string // in the names of new parts, so that they differ from the mold's
}

var ownFrame = pptFrame{area4: area4{slideX, slideY, slideW - 2*slideX, slideH - slideY - 450000}, wide: slideW, high: slideH}

type pptShapes struct {
	Type string `xml:"type,attr"`
	Sp   []struct {
		Ph *struct {
			Type string `xml:"type,attr"`
			Idx  string `xml:"idx,attr"`
		} `xml:"nvSpPr>nvPr>ph"`
		Off struct {
			X int `xml:"x,attr"`
			Y int `xml:"y,attr"`
		} `xml:"spPr>xfrm>off"`
		Ext struct {
			W int `xml:"cx,attr"`
			H int `xml:"cy,attr"`
		} `xml:"spPr>xfrm>ext"`
	} `xml:"cSld>spTree>sp"`
}

var (
	attrRE = regexp.MustCompile(`([\w:]+)\s*=\s*"([^"]*)"`)
	sizeRE = regexp.MustCompile(`<p:sldSz\b[^>]*>`)
)

func attrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRE.FindAllStringSubmatch(tag, -1) {
		out[m[1]] = m[2]
	}
	return out
}

// element is one directly inside the outermost one of an XML file, as it is
// written there.
type element struct{ name, text string }

// elements takes an XML file apart: what comes before them, they, and what
// comes after.
func elements(doc string) (head string, in []element, tail string, err error) {
	d := xml.NewDecoder(strings.NewReader(doc))
	depth, from, end := 0, 0, 0
	name := ""
	for {
		at := int(d.InputOffset())
		t, err := d.RawToken()
		if err == io.EOF && depth == 0 && head != "" {
			return head, in, doc[end:], nil
		}
		if err != nil {
			return "", nil, "", err
		}
		switch t := t.(type) {
		case xml.StartElement:
			if depth++; depth == 1 {
				end = int(d.InputOffset())
				head = doc[:end]
			} else if depth == 2 {
				name, from = t.Name.Local, at
			}
		case xml.EndElement:
			if depth--; depth == 1 {
				end = int(d.InputOffset())
				in = append(in, element{name, doc[from:end]})
			}
		}
	}
}

// pptRel is what one part has to do with another. Its target is a path, or an
// address when it's outside the file.
type pptRel struct {
	id, kind, target string
	outside          bool
	whole            string
}

func relPath(part string) string {
	return path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
}

func relsOf(parts map[string][]byte, part string) (out []pptRel) {
	var all struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:",attr"`
			Target string `xml:",attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	_ = xml.Unmarshal(parts[relPath(part)], &all)
	for _, a := range all.Rel {
		r := pptRel{id: a.ID, kind: path.Base(a.Type), target: a.Target, outside: a.Mode == "External"}
		r.whole = `<Relationship Id="` + esc(a.ID) + `" Type="` + esc(a.Type) + `" Target="` + esc(a.Target) + `"`
		if r.outside {
			r.whole += ` TargetMode="External"`
		} else if to, ok := strings.CutPrefix(a.Target, "/"); ok {
			r.target = path.Clean(to)
		} else {
			r.target = path.Join(path.Dir(part), a.Target)
		}
		r.whole += `/>`
		out = append(out, r)
	}
	return
}

const mainPart = "ppt/presentation.xml"

// NewMold reads a PowerPoint file or template.
func NewMold(data []byte) (*Mold, error) {
	bad := errors.New("That isn't a PowerPoint file (.pptx or .potx) that slides can be made with.")
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, bad
	}
	m := &Mold{parts: map[string][]byte{}}
	room := int64(200 << 20)
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			return nil, bad
		}
		in := &io.LimitedReader{R: r, N: room}
		b, err := io.ReadAll(in)
		r.Close()
		if room = in.N; err != nil || room <= 0 {
			return nil, bad
		}
		m.parts[strings.TrimPrefix(f.Name, "/")] = b
	}
	pres := string(m.parts[mainPart])
	_, in, _, err := elements(pres)
	if err != nil || !slices.ContainsFunc(in, func(e element) bool { return e.name == "sldMasterIdLst" }) {
		return nil, bad
	}
	size := attrs(sizeRE.FindString(pres))
	m.frame = pptFrame{mold: m}
	m.frame.wide, _ = strconv.Atoi(size["cx"])
	m.frame.high, _ = strconv.Atoi(size["cy"])
	if m.frame.wide < 914400 || m.frame.high < 914400 || m.frame.wide > 60_000_000 || m.frame.high > 60_000_000 {
		return nil, bad
	}
	master := ""
	for _, r := range relsOf(m.parts, mainPart) {
		switch r.kind {
		case "slideMaster":
			if master == "" {
				master = r.target
			}
		case "notesMaster":
			m.notes = r.target
		case "slide":
			m.numbers = m.numbers || bytes.Contains(m.parts[r.target], []byte(`type="sldNum"`))
		}
	}
	var on pptShapes
	if master == "" || xml.Unmarshal(m.parts[master], &on) != nil {
		return nil, bad
	}
	w, h := m.frame.wide, m.frame.high
	body := area4{w * 7 / 100, h / 4, w * 86 / 100, h * 65 / 100}
	for _, s := range on.Sp {
		if s.Ph != nil && s.Ph.Type == "body" && s.Ext.W > 0 {
			body = area4{s.Off.X, s.Off.Y, s.Ext.W, s.Ext.H}
		}
	}
	for _, r := range relsOf(m.parts, master) {
		var on pptShapes
		if r.kind != "slideLayout" || xml.Unmarshal(m.parts[r.target], &on) != nil {
			continue
		}
		l := moldLayout{path: r.target, kind: on.Type, where: body}
		inside := 0
		for _, s := range on.Sp {
			if s.Ph == nil {
				continue
			}
			ph := `<p:ph`
			if s.Ph.Type != "" {
				ph += ` type="` + esc(s.Ph.Type) + `"`
			}
			if s.Ph.Idx != "" {
				ph += ` idx="` + esc(s.Ph.Idx) + `"`
			}
			ph += `/>`
			switch s.Ph.Type {
			case "title", "ctrTitle":
				l.title = ph
			case "subTitle":
				l.sub = ph
			case "sldNum":
				l.number = ph
			case "", "obj", "body":
				if inside++; inside == 1 {
					l.body = ph
					if s.Ext.W > 0 {
						l.where = area4{s.Off.X, s.Off.Y, s.Ext.W, s.Ext.H}
					}
				}
			case "pic", "tbl", "chart", "media", "clipArt", "dgm":
				inside++
			}
		}
		l.onlyOneInside = inside == 1
		if l.title != "" {
			m.layouts = append(m.layouts, l)
		}
	}
	if len(m.layouts) == 0 {
		return nil, bad
	}
	m.frame.area4 = body
	if l, ok := m.layout("obj", "tx"); ok {
		m.frame.area4 = l.where
	}
	return m, nil
}

// layout is the first of the wanted kinds that there is.
func (m *Mold) layout(kinds ...string) (moldLayout, bool) {
	for _, k := range kinds {
		var best *moldLayout
		for i, l := range m.layouts {
			text := k == "obj" || k == "tx"
			if l.kind != k || text && !l.onlyOneInside {
				continue
			}
			if best == nil || text && l.where.w*l.where.h > best.where.w*best.where.h { // the one with the most room
				best = &m.layouts[i]
			}
		}
		if best != nil {
			return *best, true
		}
	}
	return m.layouts[0], false
}

// deck is a deck made with the mold.
func (m *Mold) deck(title string, slides []Slide, pics Pics) []byte {
	parts := maps.Clone(m.parts)
	types := map[string]string{}
	kept, ids := "", ""
	names := strings.Join(slices.Collect(maps.Keys(parts)), "\n")
	for _, r := range relsOf(parts, mainPart) {
		names += "\n" + r.id
		switch r.kind {
		// viewProps, revisionInfo and changesInfo tell of the old slides too.
		case "slide", "vbaProject", "customXml", "commentAuthors", "authors", "tags", "viewProps", "revisionInfo", "changesInfo":
			delete(parts, r.target)
		default:
			kept += r.whole
		}
	}
	// A mold can come from here itself, with new parts of its own.
	frame := m.frame
	frame.tag = "Glimmer"
	for i := 2; strings.Contains(strings.ToLower(names), strings.ToLower(frame.tag)); i++ {
		frame.tag = fmt.Sprintf("Glimmer%d_", i)
	}
	tag := frame.tag
	add := func(kind, target string) string {
		id := "rId" + tag + strconv.Itoa(len(types)+1)
		types[path.Join("ppt", target)] = kind
		kept += `<Relationship Id="` + id + `" Type="` + relNS + path.Base(kind) + `" Target="` + target + `"/>`
		return id
	}
	z := newZip()
	media, notes, notesList := 0, m.notes, ""
	for i, s := range slides {
		n := tag + strconv.Itoa(i+1)
		r := &rels{}
		file := "ppt/slides/slide" + n + ".xml"
		body, layout := moldSlide(s, r, z, pics, &media, i == 0, title, frame)
		r.add("slideLayout", beside(layout.path), false)
		if m.numbers && layout.number != "" && layout.kind != "title" {
			body += `<p:sp><p:nvSpPr><p:cNvPr id="900" name="Slide number"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr>` + layout.number + `</p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:fld id="{B6F15528-21DE-4FAA-801E-634DDDAF4B2B}" type="slidenum"><a:rPr lang="en-US"/><a:t>` + strconv.Itoa(i+1) + `</a:t></a:fld></a:p></p:txBody></p:sp>`
		}
		if s.Notes != "" {
			if notes == "" {
				notes = "ppt/notesMasters/notesMaster" + tag + ".xml"
				notesList = `<p:notesMasterIdLst><p:notesMasterId r:id="` + add("notesMaster", "notesMasters/notesMaster"+tag+".xml") + `"/></p:notesMasterIdLst>`
				z.add(notes, notesMasterXML())
				nr := &rels{}
				nr.add("theme", "../theme/theme"+tag+".xml", false)
				z.add(relPath(notes), nr.String())
				z.add("ppt/theme/theme"+tag+".xml", pptTheme("Notes", DeckThemes[0]))
				types["ppt/theme/theme"+tag+".xml"] = "theme"
			}
			nr := &rels{}
			nr.add("notesMaster", beside(notes), false)
			nr.add("slide", "../slides/slide"+n+".xml", false)
			r.add("notesSlide", "../notesSlides/notesSlide"+n+".xml", false)
			z.add("ppt/notesSlides/notesSlide"+n+".xml", notesXML(s.Notes))
			z.add("ppt/notesSlides/_rels/notesSlide"+n+".xml.rels", nr.String())
			types["ppt/notesSlides/notesSlide"+n+".xml"] = "notesSlide"
		}
		z.add(file, xmlHead+`<p:sld`+pptNS+`><p:cSld><p:spTree>`+pptGroup+body+`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
		z.add(relPath(file), r.String())
		ids += fmt.Sprintf(`<p:sldId id="%d" r:id="%s"/>`, 256+i, add("slide", "slides/slide"+n+".xml"))
	}
	// The lists come first, in this order. What tells of the old slides, or
	// names a part that's gone, stays behind.
	lists, others := map[string]string{"notesMasterIdLst": notesList}, ""
	head, in, tail, _ := elements(string(parts[mainPart])) // NewMold has read it
	for _, e := range in {
		switch e.name {
		case "sldMasterIdLst", "handoutMasterIdLst":
			lists[e.name] = e.text
		case "notesMasterIdLst":
			lists[e.name] = cmp.Or(notesList, e.text)
		case "sldIdLst", "custShowLst", "custDataLst", "smartTags", "extLst":
		default:
			others += e.text
		}
	}
	parts[mainPart] = []byte(head + lists["sldMasterIdLst"] + lists["notesMasterIdLst"] + lists["handoutMasterIdLst"] + `<p:sldIdLst>` + ids + `</p:sldIdLst>` + others + tail)
	parts[relPath(mainPart)] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + kept + `</Relationships>`)
	parts["docProps/core.xml"] = []byte(xmlHead + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>` + esc(title) + `</dc:title></cp:coreProperties>`)
	parts["_rels/.rels"] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relNS + `officeDocument" Target="ppt/presentation.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`)
	// What only the old slides used goes with them.
	used := map[string]bool{mainPart: true, "docProps/core.xml": true}
	for todo := []string{mainPart}; len(todo) > 0; {
		p := todo[0]
		todo = todo[1:]
		used[relPath(p)] = parts[relPath(p)] != nil
		for _, r := range relsOf(parts, p) {
			if !r.outside && parts[r.target] != nil && !used[r.target] {
				used[r.target] = true
				todo = append(todo, r.target)
			}
		}
	}
	z.add("[Content_Types].xml", contentTypes(parts["[Content_Types].xml"], used, types))
	z.add("_rels/.rels", string(parts["_rels/.rels"]))
	for _, p := range slices.Sorted(maps.Keys(parts)) {
		if used[p] {
			z.add(p, string(parts[p]))
		}
	}
	return z.bytes()
}

// contentTypes says what every part is: the mold's that stay, and the new ones.
func contentTypes(old []byte, used map[string]bool, added map[string]string) string {
	const office = "application/vnd.openxmlformats-officedocument."
	var was struct {
		Default []struct {
			Extension   string `xml:",attr"`
			ContentType string `xml:",attr"`
		}
		Override []struct {
			PartName    string `xml:",attr"`
			ContentType string `xml:",attr"`
		}
	}
	_ = xml.Unmarshal(old, &was)
	stay := map[string]bool{}
	for p, ok := range used {
		stay[strings.ToLower(p)] = ok
	}
	// Names are the same in capitals, and each may be there only once.
	ends, over := map[string]string{}, map[string]string{}
	for _, d := range was.Default {
		ends[strings.ToLower(d.Extension)] = d.ContentType
	}
	for _, o := range was.Override {
		if p := strings.ToLower(strings.TrimPrefix(o.PartName, "/")); stay[p] {
			over[p] = `<Override PartName="` + esc(o.PartName) + `" ContentType="` + esc(o.ContentType) + `"/>`
		}
	}
	ends["jpeg"], ends["xml"], ends["rels"] = "image/jpeg", "application/xml", "application/vnd.openxmlformats-package.relationships+xml"
	kinds := map[string]string{"slide": "presentationml.slide", "notesSlide": "presentationml.notesSlide", "notesMaster": "presentationml.notesMaster", "theme": "theme"}
	put := func(p, kind string) {
		over[strings.ToLower(p)] = `<Override PartName="/` + p + `" ContentType="` + kind + `+xml"/>`
	}
	for p, kind := range added {
		put(p, office+kinds[kind])
	}
	put(mainPart, office+"presentationml.presentation.main")
	put("docProps/core.xml", "application/vnd.openxmlformats-package.core-properties")
	out := xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`
	for _, e := range slices.Sorted(maps.Keys(ends)) {
		out += `<Default Extension="` + esc(e) + `" ContentType="` + esc(ends[e]) + `"/>`
	}
	for _, p := range slices.Sorted(maps.Keys(over)) {
		out += over[p]
	}
	return out + `</Types>`
}

// beside is a part as a slide names it.
func beside(part string) string {
	if s, ok := strings.CutPrefix(part, "ppt/"); ok {
		return "../" + s
	}
	return "/" + part
}

// moldSlide lays a slide out on one of the layouts of the frame's mold.
func moldSlide(s Slide, r *rels, z *zipped, pics Pics, media *int, first bool, title string, f pptFrame) (string, moldLayout) {
	m := f.mold
	head, rest, plain := "", []para{}, true
	cols := s.Cols()
	for _, c := range cols {
		for _, p := range flow(c.Text) {
			switch {
			case p.Kind == "h" && head == "":
				head = p.text()
			case p.Kind == "pic" || p.Kind == "table" || p.Kind == "code":
				plain = false
			case p.Kind != "rule":
				rest = append(rest, p)
			}
		}
	}
	var b strings.Builder
	id := 2
	put := func(name, ph, inner string) {
		id++
		fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr>%s</p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr><a:normAutofit/></a:bodyPr><a:lstStyle/>%s</p:txBody></p:sp>`, id, name, ph, inner)
	}
	para := func(p para, pr string) string {
		if p.Kind == "quote" {
			for i := range p.Runs {
				p.Runs[i].Italic = true
			}
		}
		return `<a:p>` + pr + pptRuns(p.Runs, 0, "", r) + `</a:p>`
	}
	cover := s.Layout == "title" || s.Layout == "section" || s.Layout == "" && first && len(rest) <= 2 || s.Layout == "" && len(rest) == 0
	if cover && plain && len(cols) == 1 {
		l, ok := m.layout("title")
		if s.Layout == "section" {
			l, ok = m.layout("secHead", "title")
		}
		ph := cmp.Or(l.sub, l.body)
		if len(rest) == 0 || ok && ph != "" { // or some of it would have no place
			put("Title", l.title, `<a:p>`+pptRuns([]span{{Text: cmp.Or(head, title)}}, 0, "", r)+`</a:p>`)
			if len(rest) > 0 {
				text := ""
				for _, p := range rest {
					text += para(p, `<a:pPr marL="0" indent="0"><a:buNone/></a:pPr>`)
				}
				put("Subtitle", ph, text)
			}
			return b.String(), l
		}
	}
	if l, ok := m.layout("obj", "tx"); ok && plain && len(cols) == 1 && len(rest) > 0 && s.Layout != "quote" && s.Layout != "big" {
		put("Title", l.title, `<a:p>`+pptRuns([]span{{Text: cmp.Or(head, " ")}}, 0, "", r)+`</a:p>`)
		text := ""
		for _, p := range rest {
			pr := `<a:pPr marL="0" indent="0"><a:buNone/></a:pPr>`
			if p.Kind == "li" {
				pr = fmt.Sprintf(`<a:pPr lvl="%d"/>`, min(p.Level, 8))
				if p.List > 0 {
					pr = fmt.Sprintf(`<a:pPr lvl="%d"><a:buFont typeface="+mj-lt"/><a:buAutoNum type="arabicPeriod" startAt="%d"/></a:pPr>`, min(p.Level, 8), max(p.N, 1))
				}
			}
			if p.Kind == "h" {
				for i := range p.Runs {
					p.Runs[i].Bold = true
				}
			}
			text += para(p, pr)
		}
		put("Content", l.body, text)
		return b.String(), l
	}
	l, _ := m.layout("titleOnly", "obj", "tx")
	return pptSlide(s, r, z, pics, media, first, title, DeckTheme{}, f, l.title), l
}

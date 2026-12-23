//go:build !js || !wasm

package chat

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

// Slide is one page of a deck: Markdown, what the speaker says, and how it is
// laid out.
type Slide struct{ Body, Notes, Layout string }

// Slides splits a deck, whose slides are parted by lines of three dashes.
// What follows a line starting with "Notes:" is for the speaker.
func Slides(src string) []Slide {
	_, l := Deck(src)
	return l
}

// Deck is a deck's theme and its slides.
func Deck(src string) (string, []Slide) {
	var out []Slide
	var body, notes []string
	theme, layout := "", ""
	in, fence := false, ""
	end := func() {
		s := Slide{strings.TrimSpace(strings.Join(body, "\n")), strings.TrimSpace(strings.Join(notes, "\n")), layout}
		if s.Body != "" || s.Notes != "" {
			out = append(out, s)
		}
		body, notes, in, layout = nil, nil, false, ""
	}
	for _, l := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		if fence == "" && t == "---" {
			end()
			continue
		}
		if v, ok := strings.CutPrefix(t, "@@ theme "); ok && fence == "" {
			if v = strings.ToLower(strings.TrimSpace(v)); themeOf(v).Name == v || v == "house" {
				theme = v
			}
			continue
		}
		if v, ok := strings.CutPrefix(t, "@@ layout "); ok && fence == "" {
			if v = strings.ToLower(strings.TrimSpace(v)); isLayout(v) {
				layout = v
			}
			continue
		}
		if fence != "" && strings.HasPrefix(t, fence) {
			fence = ""
		} else if fence == "" && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")) {
			fence = t[:3]
		}
		if low := strings.ToLower(t); fence == "" && !in && (strings.HasPrefix(low, "notes:") || strings.HasPrefix(low, "note:")) {
			_, l, _ = strings.Cut(l, ":")
			in = true
		}
		if in {
			notes = append(notes, l)
		} else {
			body = append(body, l)
		}
	}
	end()
	return theme, out
}

// deckTitle is a deck's own title: its first heading.
func deckTitle(p []para, title string) string {
	for _, p := range p {
		if p.Kind == "h" {
			return p.text()
		}
	}
	return title
}

const (
	slideW, slideH = 12192000, 6858000 // 16:9, in EMU
	slideX, slideY = 838200, 1690000   // where the text starts
	pptNS          = ` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	pptGroup       = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
	pptMap         = ` bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"`
	relNS          = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
)

func pptTheme(name string, t DeckTheme) string {
	c := func(tag, hex string) string { return `<a:` + tag + `><a:srgbClr val="` + hex + `"/></a:` + tag + `>` }
	fill := strings.Repeat(`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`, 3)
	line := strings.Repeat(`<a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>`, 3)
	return xmlHead + `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="` + name + `"><a:themeElements><a:clrScheme name="` + name + `">` +
		c("dk1", t.Ink) + c("lt1", t.Paper) + c("dk2", t.Soft) + c("lt2", "F1F3F2") + c("accent1", t.Accent) + c("accent2", cmp.Or(t.Fill, "C23B2A")) + c("accent3", "B07C10") + c("accent4", "2F7D4F") + c("accent5", "6C4BB0") + c("accent6", "1F7F8C") + c("hlink", t.Accent) + c("folHlink", t.Accent) +
		`</a:clrScheme><a:fontScheme name="` + name + `"><a:majorFont><a:latin typeface="` + t.Head + `"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont><a:minorFont><a:latin typeface="` + cmp.Or(t.Body, "Calibri") + `"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme><a:fmtScheme name="` + name + `"><a:fillStyleLst>` + fill + `</a:fillStyleLst><a:lnStyleLst>` + line +
		`</a:lnStyleLst><a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst><a:bgFillStyleLst>` + fill + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
}

// PPTX is a deck as a PowerPoint file.
func PPTX(title, src string, pics Pics) []byte {
	z := newZip()
	theme, slides := Deck(src)
	if h, ok := HouseStyle(); ok && theme == "house" && h.mold != nil {
		if len(slides) == 0 {
			slides = []Slide{{Body: "# " + title}}
		}
		return h.mold.deck(title, slides, pics)
	}
	look, logo := themeOf(theme), []byte(nil)
	if h, ok := HouseStyle(); ok && theme == "house" && len(h.Mark) > 0 {
		logo = h.Mark
		z.add("ppt/media/logo.png", string(logo))
	}
	if len(slides) == 0 {
		slides = []Slide{{Body: "# " + title}}
	}
	media, noted := 0, false
	types := ""
	pres := &rels{}
	master := pres.add("slideMaster", "slideMasters/slideMaster1.xml", false)
	ids := ""
	for i, s := range slides {
		n := strconv.Itoa(i + 1)
		r := &rels{}
		r.add("slideLayout", "../slideLayouts/slideLayout1.xml", false)
		body, bg := pptSlide(s, r, z, pics, &media, i == 0, title, look, ownFrame, `<p:ph type="title"/>`), ""
		if s.Layout == "section" {
			bg = `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="` + look.fill() + `"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`
		} else if logo != nil {
			body += pptMark(logo, r)
		}
		if s.Notes != "" {
			noted = true
			r.add("notesSlide", "../notesSlides/notesSlide"+n+".xml", false)
			nr := &rels{}
			nr.add("notesMaster", "../notesMasters/notesMaster1.xml", false)
			nr.add("slide", "../slides/slide"+n+".xml", false)
			z.add("ppt/notesSlides/notesSlide"+n+".xml", notesXML(s.Notes))
			z.add("ppt/notesSlides/_rels/notesSlide"+n+".xml.rels", nr.String())
			types += `<Override PartName="/ppt/notesSlides/notesSlide` + n + `.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"/>`
		}
		z.add("ppt/slides/slide"+n+".xml", xmlHead+`<p:sld`+pptNS+`><p:cSld>`+bg+`<p:spTree>`+pptGroup+body+`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
		z.add("ppt/slides/_rels/slide"+n+".xml.rels", r.String())
		types += `<Override PartName="/ppt/slides/slide` + n + `.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`
		ids += fmt.Sprintf(`<p:sldId id="%d" r:id="%s"/>`, 256+i, pres.add("slide", "slides/slide"+n+".xml", false))
	}
	notes := ""
	if noted {
		notes = `<p:notesMasterIdLst><p:notesMasterId r:id="` + pres.add("notesMaster", "notesMasters/notesMaster1.xml", false) + `"/></p:notesMasterIdLst>`
		z.add("ppt/notesMasters/notesMaster1.xml", notesMasterXML())
		nr := &rels{}
		nr.add("theme", "../theme/theme2.xml", false)
		z.add("ppt/notesMasters/_rels/notesMaster1.xml.rels", nr.String())
		z.add("ppt/theme/theme2.xml", pptTheme("Notes", DeckThemes[0]))
		types += `<Override PartName="/ppt/notesMasters/notesMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesMaster+xml"/><Override PartName="/ppt/theme/theme2.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`
	}
	pres.add("theme", "theme/theme1.xml", false)
	z.add("ppt/presentation.xml", xmlHead+`<p:presentation`+pptNS+`><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="`+master+`"/></p:sldMasterIdLst>`+notes+`<p:sldIdLst>`+ids+fmt.Sprintf(`</p:sldIdLst><p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`, slideW, slideH))
	z.add("ppt/_rels/presentation.xml.rels", pres.String())
	z.add("ppt/theme/theme1.xml", pptTheme("Glimmer", look))
	hold := func(kind string, x, y, w, h int) string {
		return fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="%s"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr anchor="b"><a:normAutofit/></a:bodyPr><a:lstStyle/><a:p><a:endParaRPr lang="en-US"/></a:p></p:txBody></p:sp>`, x%7+2, kind, kind, x, y, w, h)
	}
	z.add("ppt/slideMasters/slideMaster1.xml", xmlHead+`<p:sldMaster`+pptNS+`><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>`+pptGroup+hold("title", slideX, 365125, slideW-2*slideX, 1150000)+
		`</p:spTree></p:cSld><p:clrMap`+pptMap+`/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst><p:txStyles><p:titleStyle><a:lvl1pPr algn="l"><a:defRPr sz="3600"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill><a:latin typeface="+mj-lt"/></a:defRPr></a:lvl1pPr></p:titleStyle><p:bodyStyle><a:lvl1pPr><a:defRPr sz="2000"/></a:lvl1pPr></p:bodyStyle><p:otherStyle><a:lvl1pPr><a:defRPr sz="1800"/></a:lvl1pPr></p:otherStyle></p:txStyles></p:sldMaster>`)
	mr := &rels{}
	mr.add("slideLayout", "../slideLayouts/slideLayout1.xml", false)
	mr.add("theme", "../theme/theme1.xml", false)
	z.add("ppt/slideMasters/_rels/slideMaster1.xml.rels", mr.String())
	z.add("ppt/slideLayouts/slideLayout1.xml", xmlHead+`<p:sldLayout`+pptNS+` type="titleOnly"><p:cSld name="Title Only"><p:spTree>`+pptGroup+hold("title", slideX, 365125, slideW-2*slideX, 1150000)+`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`)
	lr := &rels{}
	lr.add("slideMaster", "../slideMasters/slideMaster1.xml", false)
	z.add("ppt/slideLayouts/_rels/slideLayout1.xml.rels", lr.String())
	z.add("docProps/core.xml", xmlHead+`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+esc(title)+`</dc:title></cp:coreProperties>`)
	z.add("_rels/.rels", xmlHead+`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="`+relNS+`officeDocument" Target="ppt/presentation.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`)
	z.add("[Content_Types].xml", xmlHead+`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="png" ContentType="image/png"/><Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/><Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/><Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/><Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>`+types+`</Types>`)
	return z.bytes()
}

// notesXML is the page of what the speaker says.
func notesXML(notes string) string {
	var ps strings.Builder
	for _, l := range strings.Split(notes, "\n") {
		ps.WriteString(`<a:p><a:r><a:rPr lang="en-US"/><a:t>` + esc(l) + `</a:t></a:r></a:p>`)
	}
	return xmlHead + `<p:notes` + pptNS + `><p:cSld><p:spTree>` + pptGroup +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr/></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>` + ps.String() + `</p:txBody></p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`
}

func notesMasterXML() string {
	return xmlHead + `<p:notesMaster` + pptNS + `><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>` + pptGroup +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg" idx="2"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="1143000"/><a:ext cx="5486400" cy="3086100"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="4400550"/><a:ext cx="5486400" cy="3600450"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:endParaRPr lang="en-US"/></a:p></p:txBody></p:sp></p:spTree></p:cSld><p:clrMap` + pptMap + `/></p:notesMaster>`
}

// pptRuns are stretches of text at a size in hundredths of a point, or, at 0,
// the size of the place they are put in.
func pptRuns(l []span, size int, all string, r *rels) string {
	var b strings.Builder
	for _, s := range l {
		at := ""
		if size > 0 {
			at = fmt.Sprintf(` sz="%d"`, size)
		}
		if s.Bold {
			at += ` b="1"`
		}
		if s.Italic {
			at += ` i="1"`
		}
		if s.Strike {
			at += ` strike="sngStrike"`
		}
		in := all
		if s.Code {
			in += `<a:latin typeface="Consolas"/>`
		}
		if strings.HasPrefix(s.Link, "http") {
			in += `<a:hlinkClick r:id="` + r.add("hyperlink", s.Link, true) + `"/>`
		}
		for i, t := range strings.Split(s.Text, "\n") {
			if i > 0 {
				b.WriteString(`<a:br/>`)
			}
			if t != "" {
				fmt.Fprintf(&b, `<a:r><a:rPr lang="en-US"%s dirty="0">%s</a:rPr><a:t>%s</a:t></a:r>`, at, in, esc(t))
			}
		}
	}
	return b.String()
}

// pptSlide lays one slide out: its heading on top, pictures on the right, and
// everything else in a column, smaller when there is a lot of it. In the
// owner's own mold the title stays where and how that has it.
func pptSlide(s Slide, r *rels, z *zipped, pics Pics, media *int, first bool, title string, look DeckTheme, f pptFrame, titlePh string) string {
	slideX, slideY, slideW, slideH := f.x, f.y, f.w+2*f.x, f.high
	head, rest, parts := "", []para{}, [][]para{}
	var shots []para
	for _, c := range s.Cols() {
		part := []para{}
		for _, p := range flow(c.Text) {
			switch {
			case p.Kind == "h" && head == "":
				head = p.text()
			case p.Kind == "pic":
				shots = append(shots, p)
			case p.Kind != "rule":
				part = append(part, p)
			}
		}
		rest, parts = append(rest, part...), append(parts, part)
	}
	if head == "" && first {
		head = title
	}
	id := 2
	var b strings.Builder
	box := func(name, ph string, x, y, w, h int, body, inner string) {
		id++
		place := fmt.Sprintf(`<a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, x, y, w, h)
		geom, kind := `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/>`, `<p:cNvSpPr txBox="1"/>`
		if ph != "" {
			geom, kind = "", `<p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr>`
		}
		fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/>%s<p:nvPr>%s</p:nvPr></p:nvSpPr><p:spPr>%s%s</p:spPr><p:txBody><a:bodyPr wrap="square" lIns="0" rIns="0" %s><a:normAutofit/></a:bodyPr><a:lstStyle/>%s</p:txBody></p:sp>`, id, name, kind, ph, place, geom, body, inner)
	}
	runs := func(l []span, size int, all string) string { return pptRuns(l, size, all, r) }
	if s.Layout == "quote" {
		text := ""
		for _, p := range rest {
			size, all := 2000, `<a:solidFill><a:schemeClr val="tx2"/></a:solidFill>`
			if p.Kind == "quote" {
				size, all = 3200, `<a:latin typeface="+mj-lt"/>`
			}
			text += `<a:p><a:pPr algn="ctr"><a:spcAft><a:spcPts val="1800"/></a:spcAft></a:pPr>` + runs(p.Runs, size, all) + `</a:p>`
		}
		if head != "" {
			text = `<a:p><a:pPr algn="ctr"/>` + runs([]span{{Text: head}}, 2000, "") + `</a:p>` + text
		}
		box("Quote", "", 2*slideX, slideH/8, slideW-4*slideX, slideH*3/4, `anchor="ctr"`, text)
		return b.String()
	}
	if s.Layout == "title" || s.Layout == "section" || s.Layout == "big" || len(rest) == 0 && len(shots) == 0 || s.Layout == "" && first && len(rest) <= 2 && len(shots) == 0 { // a title slide
		size, ink, soft, algn := 5400, "", `<a:solidFill><a:schemeClr val="tx2"/></a:solidFill>`, ""
		switch s.Layout {
		case "section":
			if f.mold == nil { // a mold has its own colours, and no accent behind it
				ink = `<a:solidFill><a:srgbClr val="` + look.OnAccent + `"/></a:solidFill>`
				soft = ink
			}
		case "big":
			size, ink, algn = 11500, `<a:solidFill><a:schemeClr val="accent1"/></a:solidFill>`, `<a:pPr algn="ctr"/>`
			if len([]rune(head)) > 12 {
				size = 6600
			}
		}
		box("Title", titlePh, slideX, slideH/4, slideW-2*slideX, slideH*5/18, `anchor="b"`, `<a:p>`+algn+runs([]span{{Text: cmp.Or(head, title)}}, size, ink)+`</a:p>`)
		sub := ""
		for _, p := range rest {
			sub += `<a:p>` + algn + runs(p.Runs, 2400, soft) + `</a:p>`
		}
		if sub != "" {
			box("Subtitle", "", slideX, slideH*35/64, slideW-2*slideX, slideH/5, "", sub)
		}
		return b.String()
	}
	if f.mold != nil {
		id++
		fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Title"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr>%s</p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr><a:normAutofit/></a:bodyPr><a:lstStyle/><a:p>%s</a:p></p:txBody></p:sp>`, id, titlePh, runs([]span{{Text: cmp.Or(head, " ")}}, 0, ""))
	} else {
		box("Title", titlePh, slideX, 365125, slideW-2*slideX, 1150000, `anchor="b"`, `<a:p>`+runs([]span{{Text: head}}, 3600, "")+`</a:p>`)
	}
	full, tall := slideW-2*slideX, f.h
	if len(shots) > 0 && len(rest) > 0 {
		full = full*11/20 - 200000
	}
	left, across := slideX, len(parts)
	if s.Layout == "picture-left" && len(shots) > 0 && len(rest) > 0 {
		left = slideX + slideW - 2*slideX - full
	}
	width := (full - (across-1)*400000) / across
	// How many lines there are at 20 points decides the size of the text: the
	// longest column counts.
	size, perLine := 2400, float64(width)/125000
	for _, rest := range parts {
		lines := 0.0
		for _, p := range rest {
			if p.Kind == "table" {
				lines += float64(len(p.Rows)) * 1.4
				continue
			}
			for _, l := range strings.Split(p.text(), "\n") {
				lines += 1.25 + float64(int(float64(len([]rune(l)))/perLine))
			}
		}
		if fit := float64(tall) / 330000; lines > fit {
			size = min(size, max(1000, int(2000*fit/lines)/100*100))
		} else if lines >= fit/2 {
			size = min(size, 2000)
		}
	}
	column := func(rest []para, x int) {
		y, text := slideY, ""
		flush := func(h int) {
			if text != "" {
				box("Text", "", x, y, width, h, "", text)
				y, text = y+h+100000, ""
			}
		}
		used := 0.0
		for _, p := range rest {
			if p.Kind == "table" {
				flush(int(used * 330000 * float64(size) / 2000))
				used = 0
				id++
				cols, row := len(p.Rows[0]), int(float64(size)*220)
				fmt.Fprintf(&b, `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Table"/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl><a:tblPr firstRow="1"/><a:tblGrid>`, id, x, y, width, row*len(p.Rows))
				b.WriteString(strings.Repeat(fmt.Sprintf(`<a:gridCol w="%d"/>`, width/cols), cols) + `</a:tblGrid>`)
				for _, cells := range p.Rows {
					fmt.Fprintf(&b, `<a:tr h="%d">`, row)
					for i := range cols {
						c := []span{}
						if i < len(cells) {
							c = cells[i]
						}
						b.WriteString(`<a:tc><a:txBody><a:bodyPr/><a:lstStyle/><a:p>` + runs(c, size*4/5, "") + `</a:p></a:txBody><a:tcPr marL="60000" marR="60000"><a:lnL w="0"><a:noFill/></a:lnL><a:lnR w="0"><a:noFill/></a:lnR><a:lnB w="9525"><a:solidFill><a:srgbClr val="B4BDB8"/></a:solidFill></a:lnB></a:tcPr></a:tc>`)
					}
					b.WriteString(`</a:tr>`)
				}
				b.WriteString(`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
				y += row*len(p.Rows) + 150000
				continue
			}
			for _, l := range strings.Split(p.text(), "\n") {
				used += 1.25 + float64(int(float64(len([]rune(l)))/perLine))
			}
			pr := `<a:pPr><a:spcAft><a:spcPts val="800"/></a:spcAft><a:buNone/></a:pPr>`
			all, l, sz := "", p.Runs, size
			switch p.Kind {
			case "li":
				bu := `<a:buChar char="•"/>`
				if p.List > 0 {
					bu = fmt.Sprintf(`<a:buAutoNum type="arabicPeriod" startAt="%d"/>`, max(p.N, 1))
				}
				in := 280000 + 330000*min(p.Level, 5)
				pr = fmt.Sprintf(`<a:pPr marL="%d" indent="-280000"><a:spcAft><a:spcPts val="600"/></a:spcAft>%s</a:pPr>`, in, bu)
				sz -= 200 * min(p.Level, 2)
			case "h":
				for i := range l {
					l[i].Bold = true
				}
			case "quote":
				all = `<a:solidFill><a:schemeClr val="tx2"/></a:solidFill>`
				for i := range l {
					l[i].Italic = true
				}
			case "code":
				for i := range l {
					l[i].Code = true
				}
				sz = sz * 3 / 4
			}
			text += `<a:p>` + pr + runs(l, sz, all) + `</a:p>`
		}
		flush(max(slideY+tall-y, 600000))
	}
	for i, rest := range parts {
		column(rest, left+i*(width+400000))
	}
	for i, p := range shots {
		var data []byte
		if pics != nil {
			data = pics(p.Pic)
		}
		w, h := picSize(data)
		if w == 0 {
			continue
		}
		*media++
		name := fmt.Sprintf("image%s%d.jpeg", f.tag, *media)
		z.add("ppt/media/"+name, string(data))
		x, wide := slideX, slideW-2*slideX
		if len(rest) > 0 {
			x, wide = slideX+full+400000, slideW-2*slideX-full-400000
			if s.Layout == "picture-left" {
				x = slideX
			}
		}
		each := tall / len(shots)
		cw, ch := wide, h*wide/w
		if ch > each-80000 {
			cw, ch = w*(each-80000)/h, each-80000
		}
		id++
		fmt.Fprintf(&b, `<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture" descr="%s"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
			id, esc(p.text()), r.add("image", "../media/"+name, false), x+(wide-cw)/2, slideY+i*each, cw, ch)
	}
	return b.String()
}

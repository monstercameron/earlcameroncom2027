//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	stdhtml "html"
	"image"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// Markdown as Word, PDF and PowerPoint files.

// Pics gives a picture by its file ID, as a JPEG, or nil.
type Pics func(id string) []byte

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(strings.ToValidUTF8(s, "")))
	return b.String()
}

type zipped struct {
	b bytes.Buffer
	w *zip.Writer
}

func newZip() *zipped {
	z := &zipped{}
	z.w = zip.NewWriter(&z.b)
	return z
}

func (z *zipped) add(name, text string) {
	w, _ := z.w.Create(name) // writing to memory can't fail
	_, _ = w.Write([]byte(text))
}

func (z *zipped) bytes() []byte { _ = z.w.Close(); return z.b.Bytes() }

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`

type rels struct {
	b strings.Builder
	n int
}

func (r *rels) add(kind, target string, outside bool) string {
	r.n++
	id := "rId" + strconv.Itoa(r.n)
	mode := ""
	if outside {
		mode = ` TargetMode="External"`
	}
	fmt.Fprintf(&r.b, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"%s/>`, id, kind, esc(target), mode)
	return id
}

func (r *rels) String() string {
	return xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + r.b.String() + `</Relationships>`
}

func picSize(b []byte) (w, h int) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, 0
	}
	return c.Width, c.Height
}

// Docx is a Word document.
func Docx(title, src string, pics Pics) []byte { return docxOf(title, flow(src), pics) }

func docxOf(title string, ps []para, pics Pics) []byte {
	z, r := newZip(), &rels{}
	marks := &tracked{by: "Glimmer", at: time.Now()}
	r.add("styles", "styles.xml", false)
	r.add("numbering", "numbering.xml", false)
	var b strings.Builder
	runs := func(l []span) string {
		var b strings.Builder
		for _, s := range l {
			p := ""
			if s.Code {
				p += `<w:rStyle w:val="Code"/>`
			}
			if s.Link != "" {
				p += `<w:rStyle w:val="Hyperlink"/>`
			}
			if s.Bold {
				p += `<w:b/>`
			}
			if s.Italic {
				p += `<w:i/>`
			}
			if s.Strike {
				p += `<w:strike/>`
			}
			tag := "w:t"
			if s.Op == '-' {
				tag = "w:delText"
			}
			t := marks.around(s.Op, `<w:r><w:rPr>`+p+`</w:rPr><`+tag+` xml:space="preserve">`+strings.ReplaceAll(esc(s.Text), "&#xA;", `</`+tag+`><w:br/><`+tag+` xml:space="preserve">`)+`</`+tag+`></w:r>`)
			if strings.HasPrefix(s.Link, "http") || strings.HasPrefix(s.Link, "mailto:") {
				t = `<w:hyperlink r:id="` + r.add("hyperlink", s.Link, true) + `">` + t + `</w:hyperlink>`
			}
			b.WriteString(t)
		}
		return b.String()
	}
	op := byte(0) // of the paragraph being written
	write := func(props, inner string) {
		if op != 0 {
			props += `<w:rPr>` + marks.sign(op) + `</w:rPr>`
		}
		b.WriteString(`<w:p><w:pPr>` + props + `</w:pPr>` + inner + `</w:p>`)
	}
	style := func(s string) string { return `<w:pStyle w:val="` + s + `"/>` }
	write(style("Title"), runs([]span{{Text: title}}))
	lists, media := 0, 0
	for i, p := range ps {
		if op = p.Op; op != 0 {
			p.Runs = signed(p.Runs, op)
			for r := range p.Rows {
				for c := range p.Rows[r] {
					p.Rows[r][c] = signed(p.Rows[r][c], op)
				}
			}
		}
		switch p.Kind {
		case "h":
			if i == 0 && p.Level == 1 && strings.EqualFold(strings.TrimSpace(p.text()), strings.TrimSpace(title)) {
				continue // the title is there already
			}
			write(style("Heading"+strconv.Itoa(min(p.Level, 6))), runs(p.Runs))
		case "li":
			lists = max(lists, p.List)
			l := p.Runs
			if p.Done != nil {
				l = append([]span{{Text: map[bool]string{true: "☑ ", false: "☐ "}[*p.Done]}}, l...)
			}
			write(style("ListParagraph")+fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, min(p.Level, 5), p.List+1), runs(l))
		case "quote":
			write(style("Quote"), runs(p.Runs))
		case "code":
			write(style("CodeBlock"), runs(p.Runs))
		case "rule":
			write(`<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="999999"/></w:pBdr>`, "")
		case "table":
			b.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="5000" w:type="pct"/></w:tblPr><w:tblGrid>` + strings.Repeat(`<w:gridCol/>`, len(p.Rows[0])) + `</w:tblGrid>`)
			for i, row := range p.Rows {
				b.WriteString(`<w:tr>`)
				if i == 0 || op != 0 {
					b.WriteString(`<w:trPr>` + map[bool]string{true: `<w:tblHeader/>`}[i == 0] + marks.sign(op) + `</w:trPr>`)
				}
				for _, c := range row {
					b.WriteString(`<w:tc><w:tcPr/><w:p><w:pPr><w:spacing w:after="0"/></w:pPr>` + runs(c) + `</w:p></w:tc>`)
				}
				b.WriteString(`</w:tr>`)
			}
			b.WriteString(`</w:tbl>`)
			op = 0
			write("", "")
		case "pic":
			data := []byte(nil)
			if pics != nil {
				data = pics(p.Pic)
			}
			w, h := picSize(data)
			if w == 0 || op == '-' {
				write("", runs(p.Runs))
				continue
			}
			media++
			name := fmt.Sprintf("media/image%d.jpeg", media)
			z.add("word/"+name, string(data))
			const wide = 5760000 // 16 cm in EMU
			cx := min(w*9525, wide)
			cy := h * cx / w
			fmt.Fprintf(&b, `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Picture %d" descr="%s"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="Picture %d"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
				cx, cy, media, media, esc(p.text()), media, media, r.add("image", name, false), cx, cy)
		default:
			write("", runs(p.Runs))
		}
	}
	docxHeads, onTop := "", ""
	if h, ok := HouseStyle(); ok && len(h.Mark) > 0 {
		if head := docxHead(h.Mark); head != "" {
			docxHeads = `<Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/>`
			onTop = `<w:headerReference w:type="default" r:id="` + r.add("header", "header1.xml", false) + `"/>`
			hr := &rels{}
			hr.add("image", "media/logo.png", false)
			z.add("word/header1.xml", head)
			z.add("word/_rels/header1.xml.rels", hr.String())
			z.add("word/media/logo.png", string(h.Mark))
		}
	}
	z.add("[Content_Types].xml", xmlHead+`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="png" ContentType="image/png"/>`+docxHeads+`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`)
	z.add("_rels/.rels", xmlHead+`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`)
	z.add("docProps/core.xml", xmlHead+`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+esc(title)+`</dc:title></cp:coreProperties>`)
	z.add("word/_rels/document.xml.rels", r.String())
	z.add("word/styles.xml", docxStyles())
	z.add("word/numbering.xml", docxNumbers(lists))
	z.add("word/document.xml", xmlHead+`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><w:body>`+b.String()+
		`<w:sectPr>`+onTop+`<w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1300" w:right="1300" w:bottom="1300" w:left="1300" w:header="700" w:footer="700" w:gutter="0"/></w:sectPr></w:body></w:document>`)
	return z.bytes()
}

func docxStyles() string {
	var b strings.Builder
	st := func(id, name, ppr, rpr string) {
		fmt.Fprintf(&b, `<w:style w:type="paragraph" w:styleId="%s"><w:name w:val="%s"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/><w:pPr>%s</w:pPr><w:rPr>%s</w:rPr></w:style>`, id, name, ppr, rpr)
	}
	body, face, ink := "Georgia", "", ""
	if h, ok := HouseStyle(); ok {
		body = h.Body
		face, ink = `<w:rFonts w:ascii="`+h.Head+`" w:hAnsi="`+h.Head+`" w:cs="`+h.Head+`"/>`, `<w:color w:val="`+readable(h.Accent, "FFFFFF")+`"/>`
	}
	b.WriteString(xmlHead + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="` + body + `" w:hAnsi="` + body + `" w:cs="` + body + `"/><w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="140" w:line="288" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>`)
	st("Title", "Title", `<w:spacing w:after="260"/>`, face+ink+`<w:sz w:val="48"/>`)
	for i, sz := range []int{34, 28, 25, 23, 22, 22} {
		n := strconv.Itoa(i + 1)
		st("Heading"+n, "heading "+n, `<w:keepNext/><w:spacing w:before="300" w:after="100"/><w:outlineLvl w:val="`+strconv.Itoa(i)+`"/>`, face+`<w:b/>`+ink+`<w:sz w:val="`+strconv.Itoa(sz)+`"/>`)
	}
	st("ListParagraph", "List Paragraph", `<w:spacing w:after="60"/>`, "")
	st("Quote", "Quote", `<w:pBdr><w:left w:val="single" w:sz="18" w:space="10" w:color="999999"/></w:pBdr><w:ind w:left="400"/>`, `<w:i/><w:color w:val="555555"/>`)
	st("CodeBlock", "Code Block", `<w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/><w:spacing w:line="240" w:lineRule="auto"/>`, `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:sz w:val="18"/>`)
	b.WriteString(`<w:style w:type="character" w:styleId="Code"><w:name w:val="Code"/><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:sz w:val="19"/></w:rPr></w:style><w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:rPr><w:color w:val="1F4FBF"/><w:u w:val="single"/></w:rPr></w:style>`)
	line := func(side string) string {
		return `<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="AAAAAA"/>`
	}
	b.WriteString(`<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/><w:tblPr><w:tblBorders>` + line("top") + line("left") + line("bottom") + line("right") + line("insideH") + line("insideV") + `</w:tblBorders><w:tblCellMar><w:top w:w="60" w:type="dxa"/><w:left w:w="100" w:type="dxa"/><w:bottom w:w="60" w:type="dxa"/><w:right w:w="100" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style></w:styles>`)
	return b.String()
}

// docxNumbers defines the bullets (number 1), and a numbering for each
// ordered list, so each starts again at 1.
func docxNumbers(lists int) string {
	var b strings.Builder
	b.WriteString(xmlHead + `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	for i := 0; i <= lists; i++ {
		fmt.Fprintf(&b, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="hybridMultilevel"/>`, i)
		for l := range 6 {
			kind, mark := "bullet", []string{"•", "◦", "▪"}[l%3]
			if i > 0 {
				kind, mark = []string{"decimal", "lowerLetter", "lowerRoman"}[l%3], fmt.Sprintf("%%%d.", l+1)
			}
			fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, l, kind, mark, 500+l*400)
		}
		b.WriteString(`</w:abstractNum>`)
	}
	for i := 0; i <= lists; i++ {
		fmt.Fprintf(&b, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, i+1, i)
	}
	return b.String() + `</w:numbering>`
}

// pdfText drops what the PDF's fonts can't hold.
func pdfText(s string) string {
	return strings.Map(func(r rune) rune {
		if r > 0xFFFF || r == 0xFE0F || r == 0x200D {
			return -1
		}
		return r
	}, strings.NewReplacer("☑", "[x]", "☐", "[ ]", "→", "->", "\t", "    ").Replace(strings.ToValidUTF8(s, "")))
}

func newPDF(w, h float64) *fpdf.Fpdf {
	f := fpdf.NewCustom(&fpdf.InitType{OrientationStr: "P", UnitStr: "pt", Size: fpdf.SizeType{Wd: w, Ht: h}})
	f.AddUTF8FontFromBytes("go", "", goregular.TTF)
	f.AddUTF8FontFromBytes("go", "B", gobold.TTF)
	f.AddUTF8FontFromBytes("go", "I", goitalic.TTF)
	f.AddUTF8FontFromBytes("go", "BI", gobolditalic.TTF)
	f.AddUTF8FontFromBytes("mono", "", gomono.TTF)
	f.SetProducer("Glimmer", true)
	return f
}

// PDF is a printable document. Its fonts cover Latin, Greek and Cyrillic.
func PDF(title, src string, pics Pics) ([]byte, error) {
	const margin, size, lead = 62.0, 10.5, 15.5
	f := newPDF(595.28, 841.89)
	f.SetTitle(title, true)
	f.SetMargins(margin, margin, margin)
	f.SetAutoPageBreak(true, margin)
	f.SetFooterFunc(func() {
		f.SetY(-40)
		f.SetFont("go", "", 8)
		f.SetTextColor(110, 110, 110)
		f.CellFormat(0, 10, strconv.Itoa(f.PageNo()), "", 0, "C", false, 0, "")
		f.SetTextColor(0, 0, 0)
	})
	f.AddPage()
	if h, ok := HouseStyle(); ok {
		if len(h.Mark) > 0 && pdfMark(f, h.Mark, 595.28-margin, 30, 120, 34) {
			f.SetY(78)
		}
		f.SetTextColor(rgbOf(readable(h.Accent, "FFFFFF")))
	}
	f.SetFont("go", "", 22)
	f.MultiCell(0, 28, pdfText(title), "", "L", false)
	f.SetTextColor(0, 0, 0)
	f.Ln(8)
	pdfBody(f, flow(src), title, pics, margin, margin, size, lead)
	var b bytes.Buffer
	err := f.Output(&b)
	return b.Bytes(), err
}

// PhotosPDF puts each picture on a page of its own, as large as it goes.
func PhotosPDF(pics [][]byte) ([]byte, error) {
	if len(pics) == 0 {
		return nil, errors.New("give the names of the pictures")
	}
	const short, long, edge = 595.28, 841.89, 18.0
	f := newPDF(short, long)
	f.SetAutoPageBreak(false, 0)
	for i, data := range pics {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width*cfg.Height > 80_000_000 {
			return nil, fmt.Errorf("number %d isn't a picture that can be read", i+1)
		}
		im, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("number %d isn't a picture that can be read", i+1)
		}
		im = upright(flat(im, 2600), orientation(data))
		jpg, err := asJPEG(im, 85)
		if err != nil {
			return nil, err
		}
		w, h := float64(im.Bounds().Dx()), float64(im.Bounds().Dy())
		pw, ph := short, long
		if w > h {
			pw, ph = long, short
		}
		f.AddPageFormat("P", fpdf.SizeType{Wd: pw, Ht: ph})
		k := min((pw-2*edge)/w, (ph-2*edge)/h)
		name := strconv.Itoa(i)
		f.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "JPG"}, bytes.NewReader(jpg))
		f.ImageOptions(name, (pw-w*k)/2, (ph-h*k)/2, w*k, h*k, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
	}
	var b bytes.Buffer
	err := f.Output(&b)
	return b.Bytes(), err
}

const mostPhotos = 100

// JoinPhotos makes one PDF of attached pictures.
func (c *Chat) JoinPhotos(ctx context.Context, ids []string) (File, error) {
	var pics [][]byte
	name := ""
	if len(ids) > mostPhotos {
		return File{}, fmt.Errorf("chat: one PDF takes at most %d pictures", mostPhotos)
	}
	for _, f := range c.Store.Files(ctx, ids) {
		if !f.Image {
			continue
		}
		b, err := os.ReadFile(c.Store.Blob(f))
		if err != nil {
			return File{}, err
		}
		if pics = append(pics, b); name == "" {
			name = strings.TrimSuffix(f.Name, path.Ext(f.Name))
		}
	}
	b, err := PhotosPDF(pics)
	if err != nil {
		return File{}, err
	}
	return c.Attach(ctx, name+" ("+strconv.Itoa(len(pics))+" pages).pdf", b)
}

// DeckPDF is a deck with a slide on each page.
func DeckPDF(title, src string, pics Pics) ([]byte, error) {
	const w, h, margin = 960.0, 540.0, 56.0
	make := func() *fpdf.Fpdf {
		f := newPDF(w, h)
		f.SetTitle(title, true)
		f.SetMargins(margin, margin, margin)
		f.SetAutoPageBreak(true, 40)
		return f
	}
	theme, l := Deck(src)
	look := themeOf(theme)
	slide := func(f *fpdf.Fpdf, s Slide, size float64) {
		paper, ink := look.Paper, look.Ink
		if s.Layout == "section" {
			paper, ink = look.fill(), look.OnAccent
		}
		f.SetHeaderFunc(func() {
			f.SetFillColor(rgbOf(paper))
			f.Rect(0, 0, w, h, "F")
			if hs, ok := HouseStyle(); ok && theme == "house" && s.Layout != "section" && len(hs.Mark) > 0 {
				pdfMark(f, hs.Mark, w-22, h-46, 120, 30)
			}
		})
		f.SetTextColor(rgbOf(ink))
		f.SetMargins(margin, margin, margin)
		f.AddPage()
		page := f.PageNo()
		cols := [][]para{}
		for _, c := range s.Cols() {
			cols = append(cols, flow(c.Text))
		}
		ps := cols[0]
		few := len(cols) == 1 && len(ps) <= 2 && len(ps) > 0 && ps[len(ps)-1].Kind != "pic"
		if len(ps) > 0 && ps[0].Kind == "h" {
			big, align := size*1.8, "L"
			if s.Layout == "title" || s.Layout == "section" || s.Layout == "big" || few {
				big = 46
				f.SetY(h/2 - 60)
			}
			if s.Layout == "big" {
				big, align = 96, "C"
				if len([]rune(ps[0].text())) > 12 {
					big = 60
				}
				f.SetY(h/2 - big)
				f.SetTextColor(rgbOf(look.Accent))
			}
			f.SetFont("go", "", big)
			f.MultiCell(0, big*1.25, pdfText(ps[0].text()), "", align, false)
			f.SetTextColor(rgbOf(ink))
			f.Ln(10)
			cols[0] = ps[1:]
		} else if s.Layout == "quote" {
			f.SetY(h/2 - 90)
			size *= 1.25
		}
		// A picture beside the text is one more column.
		if beside := s.Layout == "picture" || s.Layout == "picture-left"; beside && len(cols) == 1 {
			var text, pic []para
			for _, p := range cols[0] {
				if p.Kind == "pic" {
					pic = append(pic, p)
				} else {
					text = append(text, p)
				}
			}
			if cols = [][]para{text, pic}; s.Layout == "picture-left" {
				cols = [][]para{pic, text}
			}
		}
		top, wide := f.GetY(), (w-2*margin-30*float64(len(cols)-1))/float64(len(cols))
		for i, ps := range cols {
			if f.PageNo() != page {
				break
			}
			left := margin + float64(i)*(wide+30)
			f.SetMargins(left, margin, w-left-wide)
			f.SetXY(left, top)
			pdfBody(f, ps, "", pics, left, w-left-wide, size, size*1.45)
		}
	}
	f, trial := make(), make()
	for _, s := range l {
		for _, size := range []float64{21, 18, 15, 12, 9} {
			before := trial.PageNo()
			slide(trial, s, size)
			if trial.PageNo() == before+1 || size == 9 {
				slide(f, s, size)
				break
			}
		}
	}
	var b bytes.Buffer
	err := f.Output(&b)
	return b.Bytes(), err
}

// rgbOf is a colour written as RRGGBB.
func rgbOf(hex string) (int, int, int) {
	n, _ := strconv.ParseUint(hex, 16, 32)
	return int(n >> 16), int(n >> 8 & 255), int(n & 255)
}

// pdfBody writes text between the margins: the left one, and right.
func pdfBody(f *fpdf.Fpdf, ps []para, title string, pics Pics, margin, right, size, lead float64) {
	pw, ph := f.GetPageSize()
	width := pw - margin - right
	bottom := ph - min(margin, right)
	inkR, inkG, inkB := f.GetTextColor()
	font := func(s span, size float64) {
		if s.Code {
			f.SetFont("mono", "", size*0.9)
			return
		}
		st := ""
		if s.Bold {
			st = "B"
		}
		if s.Italic {
			st += "I"
		}
		f.SetFont("go", st, size)
	}
	runs := func(l []span, size, lead float64) {
		for _, s := range l {
			font(s, size)
			t := pdfText(s.Text)
			if strings.HasPrefix(s.Link, "http") {
				if inkR+inkG+inkB < 384 { // light on dark stays as it is
					f.SetTextColor(31, 79, 191)
				}
				f.WriteLinkString(lead, t, s.Link)
				f.SetTextColor(inkR, inkG, inkB)
			} else {
				f.Write(lead, t)
			}
		}
		f.Ln(lead)
	}
	indent := func(by float64, fn func()) {
		f.SetLeftMargin(margin + by)
		f.SetX(margin + by)
		fn()
		f.SetLeftMargin(margin)
		f.SetX(margin)
	}
	for i, p := range ps {
		switch p.Kind {
		case "h":
			if i == 0 && p.Level == 1 && strings.EqualFold(strings.TrimSpace(p.text()), strings.TrimSpace(title)) {
				continue
			}
			sz := size * []float64{1.6, 1.35, 1.15, 1.05, 1, 1}[min(p.Level, 6)-1]
			f.Ln(6)
			if f.GetY() > bottom-60 {
				f.AddPage()
			}
			for i := range p.Runs {
				p.Runs[i].Bold = true
			}
			runs(p.Runs, sz, sz*1.35)
			f.Ln(3)
		case "li":
			at := 14 + float64(p.Level)*16
			mark := "•"
			if p.List > 0 {
				mark = strconv.Itoa(p.N) + "."
			}
			if p.Done != nil {
				mark = map[bool]string{true: "[x]", false: "[ ]"}[*p.Done]
			}
			f.SetFont("go", "", size)
			w := f.GetStringWidth(mark) + 5
			f.SetX(margin + at - 4)
			f.Write(lead, mark)
			indent(at+max(w, 10), func() { runs(p.Runs, size, lead) })
			f.Ln(2)
		case "quote":
			y, page := f.GetY(), f.PageNo()
			indent(14, func() { runs(p.Runs, size, lead) })
			if page == f.PageNo() {
				f.SetDrawColor(150, 150, 150)
				f.SetLineWidth(1.5)
				f.Line(margin+4, y, margin+4, f.GetY())
				f.SetLineWidth(0.5)
			}
			f.Ln(6)
		case "code":
			f.SetFont("mono", "", size*0.8)
			f.SetFillColor(243, 243, 243)
			f.SetTextColor(20, 20, 20)
			f.MultiCell(width, size*1.15, pdfText(p.text()), "", "L", true)
			f.SetTextColor(inkR, inkG, inkB)
			f.Ln(8)
		case "rule":
			f.SetDrawColor(170, 170, 170)
			f.Line(margin, f.GetY()+4, pw-right, f.GetY()+4)
			f.Ln(14)
		case "table":
			pdfTable(f, p.Rows, margin, width, bottom, size*0.86)
			f.Ln(10)
		case "pic":
			var data []byte
			if pics != nil {
				data = pics(p.Pic)
			}
			w, h := picSize(data)
			if w == 0 {
				runs(p.Runs, size, lead)
				continue
			}
			name := "pic" + p.Pic
			f.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "JPG"}, bytes.NewReader(data))
			dw := min(width, float64(w)*0.75)
			dh := float64(h) * dw / float64(w)
			if most := ph - 2*min(margin, right) - 20; dh > most {
				dw, dh = dw*most/dh, most
			}
			if f.GetY()+dh > bottom {
				f.AddPage()
			}
			f.ImageOptions(name, margin, f.GetY(), dw, dh, true, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
			f.Ln(10)
		default:
			runs(p.Runs, size, lead)
			f.Ln(6)
		}
	}
}

func pdfTable(f *fpdf.Fpdf, rows [][][]span, x, width, bottom, size float64) {
	n := len(rows[0])
	if n == 0 {
		return
	}
	// Columns share the width by how much they hold.
	want, sum := make([]float64, n), 0.0
	for _, r := range rows {
		for i := range min(n, len(r)) {
			want[i] = max(want[i], min(float64(len([]rune(spanText(r[i]))))+3, 60))
		}
	}
	for _, w := range want {
		sum += w
	}
	lead, pad := size*1.4, size*0.45
	f.SetDrawColor(180, 180, 180)
	for k, r := range rows {
		style := ""
		if k == 0 {
			style = "B"
		}
		f.SetFont("go", style, size)
		tall := 1
		cells := make([][]string, n)
		for i := range n {
			t := ""
			if i < len(r) {
				t = pdfText(spanText(r[i]))
			}
			cells[i] = f.SplitText(t, width*want[i]/sum-2*pad)
			tall = max(tall, len(cells[i]))
		}
		h := float64(tall)*lead + 2*pad
		if f.GetY()+h > bottom && h < bottom-x {
			f.AddPage()
			f.SetFont("go", style, size)
		}
		y, at := f.GetY(), x
		for i := range n {
			w := width * want[i] / sum
			f.Rect(at, y, w, h, "D")
			for l, t := range cells[i] {
				f.SetXY(at+pad, y+pad+float64(l)*lead)
				f.CellFormat(w-2*pad, lead, t, "", 0, "L", false, 0, "")
			}
			at += w
		}
		f.SetXY(x, y+h)
	}
}

var (
	officePara = regexp.MustCompile(`(?s)<(w:p|a:p)(?: [^>]*)?>.*?</(?:w:p|a:p)>`)
	officeText = regexp.MustCompile(`(?s)(<(?:w:t|a:t)(?: [^>]*)?>)([^<]*)(</(?:w:t|a:t)>)`)
)

// replaceText changes words in a Word or PowerPoint file and keeps
// everything else: styles, pictures, layout. Office programs split a
// sentence over several runs, so a match is looked for in whole paragraphs;
// the new words take the look of the first run they touch.
func replaceText(data []byte, changes map[string]string) (out []byte, n int, err error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, 0, ErrFileKind
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	total := 0
	long := longFirst(changes)
	for _, f := range z.File {
		part := strings.HasSuffix(f.Name, ".xml") && (strings.HasPrefix(f.Name, "word/") || strings.HasPrefix(f.Name, "ppt/slides/") || strings.HasPrefix(f.Name, "ppt/notesSlides/"))
		if !part {
			if err := w.Copy(f); err != nil {
				return nil, 0, err
			}
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, 0, err
		}
		src, err := io.ReadAll(io.LimitReader(r, 60<<20))
		r.Close()
		if total += len(src); err != nil || total > 300<<20 {
			return nil, 0, ErrFileKind
		}
		res := officePara.ReplaceAllStringFunc(string(src), func(p string) string {
			runs := officeText.FindAllStringSubmatch(p, -1)
			texts := make([]string, len(runs))
			for i, m := range runs {
				texts[i] = stdhtml.UnescapeString(m[2])
			}
			starts, pos := make([]int, len(texts)), 0
			for i, t := range texts {
				starts[i], pos = pos, pos+len(t)
			}
			hits := spots(strings.Join(texts, ""), long)
			if len(hits) == 0 {
				return p
			}
			n += len(hits)
			was := slices.Clone(texts)
			for _, s := range slices.Backward(hits) { // so that the places before it stay right
				first := true
				for i, t := range was {
					lo, hi := max(s.at-starts[i], 0), min(s.at+len(s.old)-starts[i], len(t))
					if lo >= len(t) || hi <= lo {
						continue
					}
					mid := ""
					if first {
						mid, first = changes[s.old], false
					}
					texts[i] = texts[i][:lo] + mid + texts[i][hi:]
				}
			}
			i := -1
			return officeText.ReplaceAllStringFunc(p, func(t string) string {
				i++
				open := runs[i][1]
				if strings.HasPrefix(open, "<w:t") {
					open = `<w:t xml:space="preserve">`
				}
				return open + esc(texts[i]) + runs[i][3]
			})
		})
		o, err := w.Create(f.Name)
		if err == nil {
			_, err = io.WriteString(o, res)
		}
		if err != nil {
			return nil, 0, err
		}
	}
	err = w.Close()
	return b.Bytes(), n, err
}

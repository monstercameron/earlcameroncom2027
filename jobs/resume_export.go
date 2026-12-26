//go:build !js || !wasm

package jobs

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/go-pdf/fpdf"
)

// RenderResumePDF produces a clean, single-column, ATS-friendly US Letter PDF using fpdf.
func RenderResumePDF(text, title, author string) ([]byte, int, int, error) {
	if strings.TrimSpace(text) == "" {
		return nil, 0, 0, InputError("Résumé text is empty.")
	}
	pdf := fpdf.New("P", "pt", "Letter", "")
	const margin = 54.0 // 0.75 in
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(true, margin)
	pdf.SetTitle(pdfSafeText(title), true)
	pdf.SetAuthor(pdfSafeText(author), true)
	pdf.SetCreator("Job Search OS", true)
	pdf.AddPage()

	lines := ParseResume(text)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	enc := func(s string) string {
		return tr(pdfSafeText(s))
	}

	pageWidth, _ := pdf.GetPageSize()
	usableW := pageWidth - 2*margin
	lastPageLines := 0
	lastPage := 1
	trackLine := func(n int) {
		p := pdf.PageNo()
		if p != lastPage {
			lastPage = p
			lastPageLines = 0
		}
		lastPageLines += n
	}

	section := ""
	for _, l := range lines {
		switch l.Kind {
		case "blank":
			pdf.Ln(4)
		case "name":
			pdf.SetFont("Helvetica", "B", 18)
			pdf.SetTextColor(20, 20, 24)
			pdf.MultiCell(usableW, 22, enc(l.Text), "", "L", false)
			pdf.Ln(2)
			trackLine(1)
		case "headline":
			pdf.SetFont("Helvetica", "", 11)
			pdf.SetTextColor(55, 65, 81)
			pdf.MultiCell(usableW, 14, enc(l.Text), "", "L", false)
			pdf.Ln(2)
			trackLine(1)
		case "contact":
			pdf.SetFont("Helvetica", "", 9.5)
			pdf.SetTextColor(75, 85, 99)
			pdf.MultiCell(usableW, 13, enc(l.Text), "", "L", false)
			pdf.Ln(4)
			trackLine(1)
		case "heading":
			section = l.Text
			pdf.Ln(6)
			if pdf.GetY() > 710 {
				pdf.AddPage()
			}
			pdf.SetFont("Helvetica", "B", 11)
			pdf.SetTextColor(17, 24, 39)
			pdf.CellFormat(usableW, 15, enc(l.Text), "", 1, "L", false, 0, "")
			y := pdf.GetY()
			pdf.SetDrawColor(156, 163, 175)
			pdf.SetLineWidth(0.6)
			pdf.Line(margin, y, pageWidth-margin, y)
			pdf.Ln(4)
			trackLine(1)
		case "role":
			pdf.Ln(3)
			pdf.SetFont("Helvetica", "B", 10.5)
			pdf.SetTextColor(17, 24, 39)
			parts := strings.SplitN(l.Text, " | ", 2)
			if len(parts) == 2 && pdf.GetStringWidth(enc(parts[0]))+pdf.GetStringWidth(enc(parts[1]))+16 <= usableW {
				leftW := usableW - pdf.GetStringWidth(enc(parts[1])) - 8
				pdf.CellFormat(leftW, 14, enc(parts[0]), "", 0, "L", false, 0, "")
				pdf.SetFont("Helvetica", "", 9.5)
				pdf.SetTextColor(75, 85, 99)
				pdf.CellFormat(usableW-leftW, 14, enc(parts[1]), "", 1, "R", false, 0, "")
			} else {
				pdf.MultiCell(usableW, 14, enc(l.Text), "", "L", false)
			}
			trackLine(1)
		case "bullet":
			pdf.SetFont("Helvetica", "", 10)
			pdf.SetTextColor(31, 41, 55)
			const indent = 12.0
			x := pdf.GetX()
			y := pdf.GetY()
			pdf.CellFormat(indent, 13, enc("-"), "", 0, "L", false, 0, "")
			pdf.SetXY(x+indent, y)
			wrapped := pdf.SplitLines([]byte(enc(l.Text)), usableW-indent)
			pdf.MultiCell(usableW-indent, 13, enc(l.Text), "", "L", false)
			pdf.SetX(margin)
			trackLine(max(1, len(wrapped)))
		default:
			label, rest, hasLabel := strings.Cut(l.Text, ": ")
			hasLabel = hasLabel && len(label) <= 32 && !strings.Contains(label, "http")
			if hasLabel {
				pdf.SetFont("Helvetica", "B", 10)
				pdf.SetTextColor(17, 24, 39)
				pdf.Write(13, enc(label+": "))
				pdf.SetFont("Helvetica", "", 10)
				pdf.SetTextColor(31, 41, 55)
				pdf.Write(13, enc(rest))
				pdf.Ln(13)
				trackLine(1)
			} else if strings.Contains(section, "PROJECT") {
				pdf.Ln(2)
				pdf.SetFont("Helvetica", "B", 10.5)
				pdf.SetTextColor(17, 24, 39)
				pdf.MultiCell(usableW, 14, enc(l.Text), "", "L", false)
				trackLine(1)
			} else {
				pdf.SetFont("Helvetica", "", 10)
				pdf.SetTextColor(31, 41, 55)
				wrapped := pdf.SplitLines([]byte(enc(l.Text)), usableW)
				pdf.MultiCell(usableW, 13, enc(l.Text), "", "L", false)
				trackLine(max(1, len(wrapped)))
			}
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), pdf.PageNo(), lastPageLines, nil
}

// EstimatePDFPages estimates PDF page count and line count on the last page.
func EstimatePDFPages(text string) (int, int) {
	_, pages, last, err := RenderResumePDF(text, "Résumé", "")
	if err != nil {
		return 0, 0
	}
	return pages, last
}

// pdfSafeText transliterates common Unicode punctuation to clean ASCII/Latin-1
// so standard Helvetica renders cleanly with zero broken glyphs.
func pdfSafeText(s string) string {
	r := strings.NewReplacer(
		"\u2013", "-", // en dash
		"\u2014", " - ", // em dash
		"\u2018", "'",
		"\u2019", "'",
		"\u201C", `"`,
		"\u201D", `"`,
		"\u2022", "-",
		"\u00B7", "|",
		"\u2026", "...",
		"\u00A0", " ",
	)
	return r.Replace(s)
}

// RenderResumeDOCX renders a clean, single-column ATS-compliant Word (.docx) document.
func RenderResumeDOCX(text, title, author string) ([]byte, error) {
	if strings.TrimSpace(text) == "" {
		return nil, InputError("Résumé text is empty.")
	}
	var body strings.Builder
	lines := ParseResume(text)
	section := ""
	for _, l := range lines {
		switch l.Kind {
		case "blank":
			continue
		case "name":
			body.WriteString(docxParagraph(l.Text, 36, true, false, false, 60))
		case "headline":
			body.WriteString(docxParagraph(l.Text, 22, false, false, false, 40))
		case "contact":
			body.WriteString(docxParagraph(l.Text, 19, false, false, false, 120))
		case "heading":
			section = l.Text
			body.WriteString(docxParagraph(l.Text, 22, true, true, false, 80))
		case "role":
			body.WriteString(docxParagraph(l.Text, 21, true, false, false, 40))
		case "bullet":
			body.WriteString(docxParagraph("• "+l.Text, 20, false, false, true, 40))
		default:
			label, rest, hasLabel := strings.Cut(l.Text, ": ")
			hasLabel = hasLabel && len(label) <= 32 && !strings.Contains(label, "http")
			if hasLabel {
				body.WriteString(`<w:p><w:pPr><w:spacing w:after="40"/></w:pPr>` +
					`<w:r><w:rPr><w:rFonts w:ascii="Arial" w:hAnsi="Arial"/><w:b/><w:sz w:val="20"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(label+": ") + `</w:t></w:r>` +
					`<w:r><w:rPr><w:rFonts w:ascii="Arial" w:hAnsi="Arial"/><w:sz w:val="20"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(rest) + `</w:t></w:r></w:p>`)
			} else if strings.Contains(section, "PROJECT") {
				body.WriteString(docxParagraph(l.Text, 21, true, false, false, 40))
			} else {
				body.WriteString(docxParagraph(l.Text, 20, false, false, false, 60))
			}
		}
	}

	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:body>` + body.String() + `
<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1080" w:right="1080" w:bottom="1080" w:left="1080"/></w:sectPr>
</w:body></w:document>`

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>
</Types>`

	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>
</Relationships>`

	coreProps := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>%s</dc:title><dc:creator>%s</dc:creator></cp:coreProperties>`, xmlEscape(title), xmlEscape(author))

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"[Content_Types].xml": contentTypes,
		"_rels/.rels":         rels,
		"word/document.xml":   docXML,
		"docProps/core.xml":   coreProps,
	}
	for name, content := range files {
		fw, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func docxParagraph(text string, halfPts int, bold, rule, indent bool, after int) string {
	var ppr strings.Builder
	fmt.Fprintf(&ppr, `<w:spacing w:before="%d" w:after="%d"/>`, map[bool]int{true: 140, false: 0}[rule], after)
	if rule {
		ppr.WriteString(`<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="2" w:color="999999"/></w:pBdr>`)
	}
	if indent {
		ppr.WriteString(`<w:ind w:left="280" w:hanging="180"/>`)
	}
	var rpr strings.Builder
	rpr.WriteString(`<w:rFonts w:ascii="Arial" w:hAnsi="Arial"/>`)
	if bold {
		rpr.WriteString(`<w:b/>`)
	}
	fmt.Fprintf(&rpr, `<w:sz w:val="%d"/>`, halfPts)
	return `<w:p><w:pPr>` + ppr.String() + `</w:pPr><w:r><w:rPr>` + rpr.String() + `</w:rPr><w:t xml:space="preserve">` + xmlEscape(text) + `</w:t></w:r></w:p>`
}

func xmlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			if r == '\t' || r == '\n' || r >= 0x20 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

var nonSlugRe = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// ResumeFilename builds a clean filename stem like "Earl-Cameron-Resume".
func ResumeFilename(name string) string {
	s := strings.Trim(nonSlugRe.ReplaceAllString(strings.TrimSpace(name), "-"), "-")
	if s == "" {
		return "Resume"
	}
	return s + "-Resume"
}

func companySlug(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "job"
	}
	return res
}

// ExportResumeFiles writes PDF, DOCX, and TXT copies into appsDir/<jobID>-<company>/.
func ExportResumeFiles(appsDir, candidateName, company string, jobID int64, content string) (map[string]string, error) {
	if appsDir == "" {
		return nil, nil
	}
	dir := filepath.Join(appsDir, fmt.Sprintf("%d-%s", jobID, companySlug(company)))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	stem := ResumeFilename(candidateName)
	title := strings.TrimSpace(candidateName + " Résumé")
	pdfBytes, _, _, err := RenderResumePDF(content, title, candidateName)
	if err != nil {
		return nil, err
	}
	docxBytes, err := RenderResumeDOCX(content, title, candidateName)
	if err != nil {
		return nil, err
	}
	paths := map[string]string{
		"pdf":  filepath.Join(dir, stem+".pdf"),
		"docx": filepath.Join(dir, stem+".docx"),
		"txt":  filepath.Join(dir, stem+".txt"),
	}
	if err := os.WriteFile(paths["pdf"], pdfBytes, 0o640); err != nil {
		return nil, err
	}
	if err := os.WriteFile(paths["docx"], docxBytes, 0o640); err != nil {
		return nil, err
	}
	if err := os.WriteFile(paths["txt"], []byte(strings.TrimSpace(content)+"\n"), 0o640); err != nil {
		return nil, err
	}
	return paths, nil
}

//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// taken is a document's XML with its tracked changes made, or refused.
func taken(doc string, accept bool) string {
	in, out := "ins", "del"
	if !accept {
		in, out = out, in
	}
	doc = regexp.MustCompile(`<w:`+out+` [^>]*[^/]>.*?</w:`+out+`>`).ReplaceAllString(doc, "")
	doc = regexp.MustCompile(`</?w:`+in+`( [^>]*[^/])?>`).ReplaceAllString(doc, "")
	var b strings.Builder
	for _, m := range regexp.MustCompile(`<w:(?:t|delText)(?: [^>]*)?>([^<]*)<|</w:p>`).FindAllStringSubmatch(doc, -1) {
		if m[0] == "</w:p>" {
			b.WriteByte('\n')
		}
		b.WriteString(m[1])
	}
	return regexp.MustCompile(`\n+`).ReplaceAllString(b.String(), "\n")
}

func wellFormed(t *testing.T, s string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(s))
	for {
		if _, err := d.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatal(err, s)
		}
	}
}

func TestDocxChanges(t *testing.T) {
	was := "# Rules\n\nThe crew meets on **Monday** at nine.\n\nOld rule.\n\n- One\n- Two\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nEnd."
	now := "# Rules\n\nThe crew meets on **Friday** at ten sharp.\n\n- One\n- Two\n- Three\n\n| a | b |\n|---|---|\n| 1 | 3 |\n\nEnd."
	p := parts(t, DocxChanges("Doc", was, now, nil))
	doc := p["word/document.xml"]
	wellFormed(t, doc)
	if got := taken(doc, true); !strings.Contains(got, "The crew meets on Friday at ten sharp.\nOne\nTwo\nThree\n") || strings.Contains(got, "Old rule") {
		t.Error(got)
	}
	if got := taken(doc, false); !strings.Contains(got, "The crew meets on Monday at nine.\nOld rule.\nOne\nTwo\n") || strings.Contains(got, "Three") {
		t.Error(got)
	}
	if !strings.Contains(doc, `<w:delText xml:space="preserve">Monday</w:delText>`) || !strings.Contains(doc, `<w:trPr><w:ins `) && !strings.Contains(doc, `<w:trPr><w:tblHeader/><w:ins `) {
		t.Error(doc)
	}
	if doc := parts(t, Docx("Doc", was, nil))["word/document.xml"]; strings.Contains(doc, "w:ins") {
		t.Error("a plain document has changes")
	}
	if dir := os.Getenv("KEEP"); dir != "" {
		_ = os.WriteFile(dir+"/changes.docx", DocxChanges("Doc", was, now, nil), 0o644)
	}
	// A canvas gets it back as two versions.
	o, err := OpenFile("doc.docx", DocxChanges("Doc", was, now, nil), nil)
	if err != nil || !strings.Contains(o.Before, "**Monday** at nine") || !strings.Contains(o.Content, "**Friday** at ten sharp") || strings.Contains(o.Content, "Old rule") || !strings.Contains(o.Before, "Old rule") {
		t.Error(err, o.Before, o.Content)
	}
	d, err := ReadDoc("doc.docx", DocxChanges("Doc", was, now, nil))
	if err != nil || !strings.Contains(d.Text, "[-Monday-][+Friday+]") || !strings.Contains(d.Note, "tracked") {
		t.Error(err, d.Note, d.Text)
	}
}

func TestReviewDocx(t *testing.T) {
	src := Docx("Lease", "The *tenant* pays **500 dollars** a month & keeps the boat clean. The tenant pays.\n\nThe owner paints it.", nil)
	at := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	out, n, err := reviewDocx(src, map[string]string{"500 dollars a month & keeps": "450 dollars a month & keeps", "The owner paints it.": "The owner paints it every year.", "tenant": "renter"}, map[string]string{"the boat clean": "How clean?\nSay it.", "owner": "Who?"}, "Glimmer", at)
	if err != nil || n != 6 {
		t.Fatal(n, err)
	}
	p := parts(t, out)
	doc := p["word/document.xml"]
	wellFormed(t, doc)
	wellFormed(t, p["word/comments.xml"])
	if got := taken(doc, true); !strings.Contains(got, "The renter pays 450 dollars a month &amp; keeps the boat clean. The renter pays.\nThe owner paints it every year.") {
		t.Error(got)
	}
	if got := taken(doc, false); !strings.Contains(got, "The tenant pays 500 dollars a month &amp; keeps the boat clean. The tenant pays.\nThe owner paints it.") {
		t.Error(got)
	}
	if !strings.Contains(doc, `<w:rPr><w:b/></w:rPr><w:delText xml:space="preserve">500</w:delText>`) {
		t.Error("the look is lost", doc)
	}
	if strings.Count(doc, "commentRangeStart") != 2 || !strings.Contains(p["[Content_Types].xml"], "comments+xml") || !strings.Contains(p["word/_rels/document.xml.rels"], "comments.xml") {
		t.Error(doc, p["[Content_Types].xml"])
	}
	if dir := os.Getenv("KEEP"); dir != "" {
		_ = os.WriteFile(dir+"/review.docx", out, 0o644)
	}
	o, err := OpenFile("lease.docx", out, nil)
	if err != nil || len(o.Remarks) != 2 || o.Remarks[0].Quote != "the boat clean" || o.Remarks[0].Text != "Glimmer: How clean?\nSay it." {
		t.Error(err, o.Remarks)
	}
	d, _ := ReadDoc("lease.docx", out)
	if !strings.Contains(d.Text, "Comment 0, by Glimmer: How clean?") || !strings.Contains(d.Text, "[comment 0]") {
		t.Error(d.Text)
	}
	// A second review goes on from the first.
	if out, n, err = reviewDocx(out, nil, map[string]string{"The": "Again"}, "Ana", at); err != nil || n != 1 || !strings.Contains(parts(t, out)["word/comments.xml"], `w:id="2" w:author="Ana"`) {
		t.Error(n, err)
	}
	if _, _, err := reviewDocx(src, map[string]string{"landlord": "x"}, nil, "G", at); err == nil || !strings.Contains(err.Error(), "landlord") {
		t.Error(err)
	}
	r := RunCode(context.Background(), `reviewDOCX("lease.docx", {changes: {"tenant": "renter"}, comments: {"clean": "How?"}}, "reviewed.docx")`, []Blob{{Name: "lease.docx", Data: src}}, nil)
	if r.Err != "" || len(r.Files) != 1 || r.Files[0].Name != "reviewed.docx" || !strings.Contains(r.Out, "3") {
		t.Error(r.Err, r.Out)
	}
}

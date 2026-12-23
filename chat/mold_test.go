package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"regexp"
	"strings"
	"testing"
)

func TestMold(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	defer house.Store(nil)
	// A deck of ours is a template too: with one layout, and notes.
	file := PPTX("Old", "# Old secret\n\nNotes: old words\n---\n# Two\n\n![](red.jpg)", redPic)
	f, err := c.Attach(ctx, "House.pptx", file)
	if err != nil {
		t.Fatal(err)
	}
	style := House{Name: "Harbour", Accent: "1F4FBF", Paper: "FFFFFF", Ink: "111111", Deck: f.ID}
	if err := c.SetHouse(ctx, style); err != nil {
		t.Fatal(err)
	}
	const src = "@@ theme house\n# Tides\n\nA talk\n\nNotes: Smile.\n---\n## Points\n\n- one\n- two\n---\n## Table\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n![](red.jpg)"
	b := PPTX("Tides <1>", src, redPic)
	p := parts(t, b)
	all := ""
	for name, v := range p {
		if strings.HasSuffix(name, ".xml") {
			all += v
		}
	}
	if strings.Contains(all, "Old secret") || strings.Contains(all, "old words") || p["ppt/slides/slide1.xml"] != "" {
		t.Error("the template's own slides came along")
	}
	if p["ppt/slides/slideGlimmer3.xml"] == "" || p["ppt/slideLayouts/slideLayout1.xml"] == "" || !strings.Contains(p["ppt/slides/slideGlimmer3.xml"], "<a:tbl>") || !strings.Contains(p["ppt/slides/_rels/slideGlimmer3.xml.rels"], "../media/") {
		t.Error("something is missing")
	}
	if n := strings.Count(p["ppt/presentation.xml"], "<p:sldId "); n != 3 {
		t.Error("slides listed:", n)
	}
	if d, err := ReadDoc("t.pptx", b); err != nil || !strings.Contains(d.Text, "Smile.") || !strings.Contains(d.Text, "two") {
		t.Errorf("can't be read back: %v %q", err, d.Text)
	}
	if h, _ := HouseStyle(); !strings.Contains(h.told(), "PowerPoint template") {
		t.Error("the model isn't told")
	}
	if p := parts(t, PPTX("Plain", "# A", nil)); p["ppt/slides/slide1.xml"] == "" {
		t.Error("another theme isn't made with it")
	}
	style.Deck = must(c.Attach(ctx, "x.txt", []byte("hello"))).ID
	if err := c.SetHouse(ctx, style); err == nil {
		t.Error("a text as a template")
	}
	for _, v := range [][]byte{nil, []byte("PK\x03\x04"), parted("a", "b")} {
		if _, err := NewMold(v); err == nil {
			t.Error("not a deck")
		}
	}
}

func parted(name, text string) []byte { z := newZip(); z.add(name, text); return z.bytes() }

// A file as PowerPoint leaves it, with much that tells of its old slides.
func TestMoldMessy(t *testing.T) {
	p := parts(t, PPTX("Old", "# Old", nil))
	put := func(name, old, new string) {
		t.Helper()
		if strings.Count(p[name], old) != 1 {
			t.Fatalf("%s has %d of %q", name, strings.Count(p[name], old), old)
		}
		p[name] = strings.Replace(p[name], old, new, 1)
	}
	put("ppt/presentation.xml", "</p:presentation>", `<p:custShowLst><p:custShow name="a" id="0"><p:sldLst/><p:extLst/></p:custShow></p:custShowLst><p:custDataLst><p:tags r:id="rId70"/></p:custDataLst><p:defaultTextStyle><a:defPPr><a:defRPr lang="de-DE"/></a:defPPr></p:defaultTextStyle><p:extLst><p:ext uri="old sections"/></p:extLst></p:presentation>`)
	put("ppt/_rels/presentation.xml.rels", "</Relationships>", `<Relationship Target="tags/tag1.xml" Id="rId70" Type="`+relNS+`tags"></Relationship><Relationship Id="rId71" Type="`+relNS+`viewProps" Target="/ppt/viewProps.xml"/></Relationships>`)
	p["ppt/tags/tag1.xml"], p["ppt/viewProps.xml"] = "<a/>", "<a/>"
	p["ppt/_rels/viewProps.xml.rels"] = `<Relationships><Relationship Id="rId1" Type="` + relNS + `slide" Target="slides/slide1.xml"/></Relationships>`
	put("ppt/slideLayouts/_rels/slideLayout1.xml.rels", "</Relationships>", `<Relationship Id="rId9" Type="`+relNS+`image" Target="../media/image1.jpeg"/></Relationships>`)
	p["ppt/media/image1.jpeg"] = "the house's own"
	put("[Content_Types].xml", `<Default Extension="jpeg" ContentType="image/jpeg"/>`, `<Default ContentType="image/jpeg" Extension="JPEG"/>`)
	pack := func() []byte {
		z := newZip()
		for name, text := range p {
			z.add(name, text)
		}
		return z.bytes()
	}
	const src = "# Tides\n---\n@@ layout section\n# Part\n\ntwo | \n\n![](red.jpg)\n---\n## Picture\n\n![](red.jpg)\n\nNotes: Hi."
	file := pack()
	for round := range 3 { // what it makes can be a mold again
		m, err := NewMold(file)
		if err != nil {
			t.Fatal(round, err)
		}
		_, slides := Deck(src)
		file = m.deck("New", slides, redPic)
		z, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, f := range z.File {
			if n := strings.ToLower(f.Name); seen[n] {
				t.Error(round, "twice in the file:", f.Name)
			} else {
				seen[n] = true
			}
		}
		p := parts(t, file)
		if p["ppt/media/image1.jpeg"] != "the house's own" || p["ppt/viewProps.xml"]+p["ppt/tags/tag1.xml"] != "" {
			t.Error(round, "the wrong parts stayed")
		}
		pres := p["ppt/presentation.xml"]
		if strings.Contains(pres, "cust") || strings.Contains(pres, "old sections") || !strings.Contains(pres, `lang="de-DE"`) {
			t.Error(round, pres)
		}
		types, all := map[string]bool{}, struct {
			Default []struct {
				Extension string `xml:",attr"`
			}
			Override []struct {
				PartName string `xml:",attr"`
			}
		}{}
		if err := xml.Unmarshal([]byte(p["[Content_Types].xml"]), &all); err != nil {
			t.Fatal(err)
		}
		for _, d := range all.Default {
			all.Override = append(all.Override, struct {
				PartName string `xml:",attr"`
			}{"." + d.Extension})
		}
		for _, o := range all.Override {
			n := strings.ToLower(o.PartName)
			if types[n] || n[0] == '/' && !seen[n[1:]] {
				t.Error(round, "twice, or not there:", o.PartName)
			}
			types[n] = true
		}
		// Every r:id in a part has its line, and every line its part.
		raw := map[string][]byte{}
		for name, text := range p {
			raw[name] = []byte(text)
		}
		for name, text := range p {
			if strings.HasSuffix(name, ".rels") || !strings.HasSuffix(name, ".xml") {
				continue
			}
			if strings.Contains(text, `val=""`) {
				t.Error(round, "an empty colour in", name)
			}
			ids := map[string]bool{}
			for _, r := range relsOf(raw, name) {
				if ids[r.id] || raw[r.target] == nil {
					t.Error(round, name, "leads nowhere, or twice:", r)
				}
				ids[r.id] = true
			}
			for _, m := range regexp.MustCompile(`r:(?:id|embed)="([^"]*)"`).FindAllStringSubmatch(text, -1) {
				if !ids[m[1]] {
					t.Error(round, name, "names", m[1])
				}
			}
		}
	}
}

// A title slide with more text than the template's has places for.
func TestMoldKeepsText(t *testing.T) {
	p := parts(t, PPTX("Old", "# Old", nil))
	p["ppt/slideLayouts/slideLayout1.xml"] = strings.Replace(p["ppt/slideLayouts/slideLayout1.xml"], `type="titleOnly"`, `type="title"`, 1)
	z := newZip()
	for name, text := range p {
		z.add(name, text)
	}
	m, err := NewMold(z.bytes())
	if err != nil {
		t.Fatal(err)
	}
	_, slides := Deck("# Tides\n\nA talk by Ada")
	if s := parts(t, m.deck("T", slides, nil))["ppt/slides/slideGlimmer1.xml"]; !strings.Contains(s, "Tides") || !strings.Contains(s, "A talk by") || !strings.Contains(s, "Ada") {
		t.Error(s)
	}
}

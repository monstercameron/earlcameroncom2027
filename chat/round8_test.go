//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEmptyCells(t *testing.T) {
	const src = "Day,Name,Fish,Note\n2026-01-05,Ada,5,\n2026-02-10,,7,hey\n2026-03-15,Cy,9,\n"
	for _, tc := range [][2]string{
		{`=IF(B3="","blank","x")`, "blank"}, {`=B3=""`, "TRUE"}, {`=B2=""`, "FALSE"}, {`=""<>B3`, "FALSE"}, {`=AND(B3="",C3>1)`, "TRUE"}, {`=NOT(B3="")`, "FALSE"}, {`=B3=0`, "TRUE"}, {`=B3<5`, "TRUE"},
		{`=IF(VLOOKUP("Cy",B2:D4,3,FALSE)="","none","x")`, "none"}, {`=IFS(B3="","e",TRUE,"f")`, "e"},
		{`=COUNTIF(D2:D4,"")`, "2"}, {`=COUNTIF(D2:D4,"<>")`, "1"}, {`=COUNTIF(D2:D4,"<>hey")`, "2"}, {`=COUNTIF(B2:B4,"*a")`, "1"}, {`=COUNTIF(B2:B4,"??")`, "1"}, {`=COUNTIF(C2:C4,">5")`, "2"}, {`=COUNTIF(B:B,"ada")`, "1"},
		{`=SUM(COUNTIF(B2:B4,{"Ada","Cy"}))`, "2"}, {`=SUMIF(D2:D4,"",C2:C4)`, "14"}, {`=SUMIF(D2:D4,"",C2)`, "14"}, {`=SUMIF(C2:C4,">=7")`, "16"}, {`=SUMIFS(C2:C4,D2:D4,"",B2:B4,"C*")`, "9"}, {`=SUMIFS(C2:C4,D2:D3,"")`, "#VALUE!"},
		{`=COUNTIFS(A2:A4,">="&"2026-02-01")`, "2"}, {`=COUNTIFS(A2:A4,">="&A3)`, "2"}, {`=AVERAGEIF(D2:D4,"",C2:C4)`, "7"}, {`=AVERAGEIFS(C2:C4,D2:D4,"zz")`, "#DIV/0!"}, {`=MAXIFS(A2:A4,D2:D4,"")`, "2026-03-15"}, {`=MINIFS(C2:C4,D2:D4,"")`, "5"},
		{`=COUNTIF(B2:B4,"~*")`, "0"}, {`=COUNTIF(C2:C4,C2)+IF(D2<>"",1,2)`, "3"},
		// left out
		{`=IF(C2>1,,5)`, "0"}, {`=IF(C2>9,5,)`, "0"}, {`=XLOOKUP(8,C2:C4,B2:B4,,1)`, "Cy"}, {`=XLOOKUP("Q",B2:B4,C2:C4,,0)`, "#N/A"}, {`=XLOOKUP("Q",B2:B4,C2:C4,"none")`, "none"},
		// others the library lacks
		{`=OFFSET(C2,1,0)`, "7"}, {`=SUM(OFFSET(C2,0,0,3,1))`, "21"}, {`=OFFSET(C2,-5,0)`, "#REF!"}, {`=WRAPROWS(C2:C4,2,0)`, "5,7 / 9,0"}, {`=WRAPCOLS(C2:C4,2,0)`, "5,9 / 7,0"},
		{`=MAP(C2:C4,LAMBDA(x,x*2))`, "10 / 14 / 18"}, {`=BYROW(A2:C4,LAMBDA(r,MAX(r)>46060))`, "FALSE / TRUE / TRUE"}, {`=BYCOL(C2:C4,SUM)`, "21"}, {`=REDUCE(1,C2:C4,LAMBDA(a,b,a*b))`, "315"}, {`=SCAN(0,C2:C4,LAMBDA(a,b,a+b))`, "5 / 12 / 21"}, {`=MAKEARRAY(2,2,LAMBDA(r,c,r*c))`, "1,2 / 2,4"}, {`=EXPAND(C2:C3,3,1,0)`, "5 / 7 / 0"},
		{`=IF(COUNTIF(C2:C4,5)>0,ROW(),0)`, "1"}, {`=COUNTIF(C2:C4,5)+COLUMN()`, "8"},
	} {
		l := Sheets(src)
		l[0].put(0, 6, tc[0])
		var rows []string
		for _, r := range Values(l)[0].Rows {
			if len(r) > 6 && strings.Join(r[6:], "") != "" {
				rows = append(rows, strings.Join(r[6:], ","))
			}
		}
		if got := strings.Join(rows, " / "); got != tc[1] {
			t.Errorf("%s\n got %s\nwant %s", tc[0], got, tc[1])
		}
	}
	// Formulas that rest on others further down, however many.
	var b strings.Builder
	b.WriteString("n,left\n")
	for i := range 40 {
		fmt.Fprintf(&b, "%d,\"=IF(A%d=\"\"\"\",0,COUNTIF(A%d,\"\">0\"\")+B%d)\"\n", i+1, i+3, i+2, i+3)
	}
	if v := Values(Sheets(b.String()))[0].at(1, 1); v != "39" {
		t.Error("a chain gives", v)
	}
	// In Excel they stay as they were written, and aren't formulas over ranges.
	l := Sheets(src)
	l[0].put(0, 6, `=IF(COUNTIF(D2:D4,"")>1,IF(B3="","a",),"b")`)
	x, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	if o, err := OpenFile("x.xlsx", x, nil); err != nil || !strings.Contains(o.Content, `=IF(COUNTIF(D2:D4,"""")>1,IF(B3="""",""a"",),""b"")`) {
		t.Error(err, o.Content)
	}
}

func TestChangesDontChain(t *testing.T) {
	up := map[string]string{"Section 2": "Section 3", "Section 3": "Section 4", "Section 4": "Section 5"}
	src := Docx("Lease", "See Section 2, *Section 3* and Section 4. Section 2 again.", nil)
	out, n, err := reviewDocx(src, up, nil, "G", time.Now())
	if err != nil || n != 4 {
		t.Fatal(n, err)
	}
	if got := taken(parts(t, out)["word/document.xml"], true); !strings.Contains(got, "See Section 3, Section 4 and Section 5. Section 3 again.") {
		t.Error(got)
	}
	if out, n, err = replaceText(src, up); err != nil || n != 4 {
		t.Fatal(n, err)
	}
	if d, _ := ReadDoc("a.docx", out); !strings.Contains(d.Text, "See Section 3, Section 4 and Section 5. Section 3 again.") {
		t.Error(d.Text)
	}
	if out, _, _ = replaceText(src, map[string]string{"2, Section 3 and": "x", "again": "once more"}); out != nil {
		if d, _ := ReadDoc("a.docx", out); !strings.Contains(d.Text, "See Section x Section 4. Section 2 once more.") {
			t.Error(d.Text)
		}
	}
}

func TestLettersInLetters(t *testing.T) {
	in := "From: a@b.c\r\nSubject: innermost\r\n\r\nHi"
	for i := range 6 {
		in = fmt.Sprintf("From: a@b.c\r\nSubject: s%d\r\nContent-Type: multipart/mixed; boundary=q\r\n\r\n--q\r\nContent-Type: message/rfc822\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--q--\r\n", i, base64.StdEncoding.EncodeToString([]byte(in)))
	}
	d, err := ReadDoc("a.eml", []byte(in))
	if err != nil || !strings.Contains(d.Text, "Subject: s2") || strings.Contains(d.Text, "Subject: s1") || !strings.Contains(d.Text, "can't be read") {
		t.Error(d.Text, err)
	}
}

func TestSidesGoOn(t *testing.T) {
	gate, open := make(chan struct{}), sync.Once{}
	free := func() { open.Do(func() { close(gate) }) }
	c := following(t, func(q said) turn {
		if strings.HasPrefix(q.Last, "part") {
			return turn{Text: "Found " + q.Last, Wait: func() {
				if strings.Contains(q.Last, "slow") {
					<-gate
				}
			}}
		}
		if strings.HasPrefix(q.Last, "start_chats") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		if len(q.Results) > 0 {
			return turn{Text: "Got: " + q.Results[0]}
		}
		return turn{Text: "ok"}
	})
	t.Cleanup(free)
	ctx := context.Background()
	until := func(ok func() bool) {
		t.Helper()
		for range 1000 {
			if ok() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("it never came to it")
	}

	// One that has reported is asked something more.
	cv, _ := put(t, c, Conv{}, `start_chats {"chats":[{"title":"Boats","task":"part one"}]}`)
	cv, m := put(t, c, cv, `start_chats {"chats":[{"goes_on_with":"boats","task":"part two"},{"title":"New","task":"part three"}]}`)
	if !strings.Contains(m.Plain(), "## Boats\nFound part two") || !strings.Contains(m.Plain(), "Found part three") {
		t.Error(m.Plain())
	}
	l, _ := c.Store.sidesBy(ctx, `parent_id = ?`, cv.ID)
	if len(l) != 3 || l[0].Conv != l[1].Conv {
		t.Fatalf("%+v", l)
	}
	if ms, _ := c.Store.Messages(ctx, l[0].Conv); len(ms) != 4 {
		t.Error("it should be the same chat", len(ms))
	}
	if a, _ := c.Store.Conv(ctx, l[0].Conv); !a.Archived {
		t.Error("it should be put away again")
	}
	if _, m = put(t, c, cv, `start_chats {"chats":[{"goes_on_with":"Cars","task":"part two"}]}`); !strings.Contains(m.Plain(), "no other called Cars") {
		t.Error(m.Plain())
	}

	// What the owner does with one that waits stays; and deleting the chat
	// that began them stops them.
	big := `start_chats {"later":true,"chats":[{"title":"A","task":"part slow"},{"title":"B","task":"part slow"},{"title":"C","task":"part slow"},{"title":"D","task":"part slow"}]}`
	sides := func(id string) (run, wait []Side) {
		l, _ := c.Store.sidesBy(ctx, `parent_id = ? AND told = 0`, id)
		for _, s := range l {
			if s.Status == "running" {
				run = append(run, s)
			} else {
				wait = append(wait, s)
			}
		}
		return
	}
	running3 := func(id string) bool {
		r, w := sides(id)
		if len(r) != 3 || len(w) != 1 {
			return false
		}
		for _, s := range r {
			if c.Running(s.Conv) == nil {
				return false
			}
		}
		return true
	}
	cv, _ = put(t, c, Conv{}, big)
	until(func() bool { return running3(cv.ID) })
	r, w := sides(cv.ID)
	if err := c.Delete(ctx, cv.ID, KeepCanvases); err != nil {
		t.Fatal(err)
	}
	until(func() bool {
		for _, s := range r { // it is put away a moment after it has stopped
			if a, err := c.Store.Conv(ctx, s.Conv); err != nil || c.Running(s.Conv) != nil || !a.Archived {
				return false
			}
		}
		return true
	})
	if _, err := c.Store.Conv(ctx, w[0].Conv); err == nil {
		t.Error("the one that never began is still there")
	}

	cv, _ = put(t, c, Conv{}, big)
	until(func() bool { return running3(cv.ID) })
	if _, m := put(t, c, cv, `start_chats {"chats":[{"goes_on_with":"D","task":"part two"}]}`); !strings.Contains(m.Plain(), "no other called D") && !strings.Contains(m.Plain(), "at work already") {
		t.Error("one that waits was given more", m.Plain())
	}
	_, w = sides(cv.ID)
	if err := c.Store.set(ctx, w[0].Conv, "title", "Mine now"); err != nil {
		t.Fatal(err)
	}
	free()
	until(func() bool { r, w := sides(cv.ID); return len(r)+len(w) == 0 && c.Running(cv.ID) == nil })
	if a, _ := c.Store.Conv(ctx, w[0].Conv); a.Title != "Mine now" {
		t.Error("its name was lost:", a.Title)
	}
}

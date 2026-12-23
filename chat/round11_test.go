//go:build !js || !wasm

package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func TestLockedTasksAndCards(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	shut, open := must(c.Store.SaveConv(ctx, Conv{Title: "Lawyer"})), must(c.Store.SaveConv(ctx, Conv{Title: "Boats"}))
	ts := func(cv Conv) *toolSet { return &toolSet{c: c, conv: cv, prefs: &Prefs{}} }
	if _, err := ts(shut).saveTask(ctx, `{"title":"Call the lawyer","prompt":"Ask how it went.","here":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := ts(open).saveTask(ctx, `{"title":"Tides","prompt":"Say how the tide is."}`); err != nil {
		t.Fatal(err)
	}
	// A deck of one name, from both.
	for _, v := range []struct{ conv, front string }{{open.ID, "bow"}, {shut.ID, "alimony"}} {
		if _, _, err := c.Learn(ctx, "Words", v.conv, []cards.Flash{{Front: v.front, Back: "x"}}, []string{v.front}, false); err != nil {
			t.Fatal(err)
		}
	}
	all := must(c.studied(ctx))
	if !strings.Contains(all, "alimony") || !strings.Contains(all, "bow") {
		t.Fatal(all)
	}
	if err := c.Store.exec(ctx, `UPDATE conversations SET locked = 1 WHERE id = ?`, shut.ID); err != nil {
		t.Fatal(err)
	}
	l := must(ts(open).listTasks(ctx))
	if !strings.Contains(l, "Tides") || strings.Contains(l, "awyer") {
		t.Error(l)
	}
	if l = must(ts(Conv{ID: shut.ID}).listTasks(ctx)); !strings.Contains(l, "Call the lawyer") {
		t.Error("its own chat doesn't know it:", l)
	}
	ss, _ := c.Store.Schedules(ctx)
	for _, s := range ss {
		if _, err := ts(open).saveTask(ctx, `{"id":"`+s.ID+`","time":"10:00","here":false}`); (err != nil) != (s.ConvID == shut.ID) {
			t.Error(s.Title, err)
		}
	}
	if s := must(c.studied(ctx)); strings.Contains(s, "alimony") || !strings.Contains(s, "bow") {
		t.Error(s)
	}
	// Taking away what is shown leaves the rest, and the chat takes that along.
	if err := c.DropStudy(ctx, studyID("words"), false); err != nil {
		t.Fatal(err)
	}
	if d := must(c.Store.StudyDeck(ctx, studyID("words"))); len(d.Cards) != 1 || d.Cards[0].Front != "alimony" {
		t.Errorf("%+v", d.Cards)
	}
	if err := c.Store.Delete(ctx, shut.ID, KeepCanvases); err != nil {
		t.Fatal(err)
	}
	if l, _ := c.Store.Studies(ctx); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

func TestTaskKeepsItsChat(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv, own := must(c.Store.SaveConv(ctx, Conv{Title: "Boats"})), must(c.Store.SaveConv(ctx, Conv{Title: "Tides"}))
	s, err := c.SetTask(ctx, Schedule{Title: "Tides", Prompt: "x", Every: "day", ConvID: own.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{c: c, conv: cv, prefs: &Prefs{}}
	if _, err := ts.saveTask(ctx, `{"id":"`+s.ID+`","time":"10:00","here":false}`); err != nil {
		t.Fatal(err)
	}
	if s, _ = c.Store.Schedule(ctx, s.ID); s.ConvID != own.ID || s.Minute != 600 {
		t.Errorf("%+v", s)
	}
}

// A change goes once, also over a restart; and a text that becomes again what
// it was leaves the way to it known.
func TestOnceAndAround(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	src := "a,b\n3,c\n1,d\n2,e\n"
	a := must(c.Store.OwnCanvas(ctx, "", "T", "sheet", "", src))
	at := c.Store.Shown(a.ID, src)
	edit := func(id, at string, e SheetEdit) CanvasSaved {
		t.Helper()
		d, err := c.Store.EditCanvas(ctx, a, CanvasEdit{ID: id, By: "x", Amend: true, At: at, Sheet: &e})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := edit("1", at, SheetEdit{Do: "sort", Col: 0})
	d = edit("2", d.Stamp, SheetEdit{Do: "rows+", Row: 1})
	edit("3", d.Stamp, SheetEdit{Do: "rows-", Row: 1})
	if d = edit("4", at, SheetEdit{Do: "paste", Row: 1, Col: 1, Cells: [][]string{{"C"}}}); d.Text != "a,b\n1,d\n2,e\n3,C\n" {
		t.Error(d.Text)
	}
	c.Store.edits = editors{}
	if d = edit("2", at, SheetEdit{Do: "rows+", Row: 1}); d.Text != "a,b\n1,d\n2,e\n3,C\n" {
		t.Error(d.Text)
	}
}

// History, notes and what waits go along when columns and rows both moved.
func TestCellsThroughBoth(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	src := "Food,Price\nEggs,4\nMilk,2\nBread,1\n"
	a := must(c.Store.OwnCanvas(ctx, "", "T", "sheet", "", src))
	at := c.Store.Shown(a.ID, src)
	if _, err := c.Store.AddComment(ctx, a.ID, Comment{By: "owner", Quote: "Cell B3 of the sheet “Sheet1”\n2", Text: "sure?"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Store.PutCanvas(ctx, a, "Food,Shop,Price\nButter,Aldi,3\nEggs,Aldi,4\nMilk,Lidl,2\nBread,Aldi,1\n", "m"); err != nil {
		t.Fatal(err)
	}
	if l, _ := c.Store.Comments(ctx, a.ID); !strings.HasPrefix(l[0].Quote, "Cell C4 ") {
		t.Error(l[0].Quote)
	}
	d, err := c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", At: at, Sheet: &SheetEdit{Do: "paste", Row: 3, Col: 1, Cells: [][]string{{"9"}}}})
	if err != nil || !strings.Contains(d.Text, "Bread,Aldi,9") {
		t.Error(err, d.Text)
	}
	l, err := c.Store.CellHistory(ctx, a.ID, 0, 4, 2)
	if err != nil || len(l) != 2 || l[0].Text != "9" || l[1].Text != "1" {
		t.Errorf("%v %+v", err, l)
	}
}

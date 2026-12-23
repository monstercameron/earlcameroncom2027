package chat

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestBackup(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	pr, _ := c.Store.SaveProject(ctx, Project{Name: "Boats", About: "All of them", Alone: true})
	sk, _ := c.Store.SaveSkill(ctx, Skill{Name: "Knots", Instructions: "Tie."})
	f, err := c.Attach(ctx, "plan.txt", []byte("the hull plan"))
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Store.ProjectFile(ctx, pr, f.ID, true)
	_, _ = c.Store.SaveMemory(ctx, Memory{Text: "Likes teak", Project: pr}, "owner")
	_, _ = c.Store.SaveSchedule(ctx, Schedule{Title: "Tide", Prompt: "tide?", Every: "month", TaskOpts: TaskOpts{Day: 3}})
	_, _ = c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: "https://h.example/mcp", Auth: "Bearer s3cret", Enabled: true})
	cv, _ := c.Send(ctx, Ask{Conv: Conv{ProjectID: pr, Skills: []string{sk}}, Text: "look", Files: []string{f.ID}})
	wait(t, c, cv.ID)
	page := `<script type="application/json" id="database">{"schema":["CREATE TABLE t(x)"],"queries":{"add":{"sql":"INSERT INTO t VALUES(:x)"}}}</script>`
	a, _, err := c.Store.PutCanvas(ctx, Canvas{ConvID: cv.ID, Slug: "p", Kind: "html", Title: "Page"}, page, "")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := CanvasDataOf(page)
	if _, err := c.Store.RunCanvas(ctx, a.ID, d, "add", map[string]any{"x": 42}, true); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Store.AddComment(ctx, a.ID, Comment{By: "owner", Text: "nice"})
	var b bytes.Buffer
	if err := c.Backup(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "s3cret") {
		t.Error("the backup holds a password")
	}
	c2 := newChat(t)
	for i, want := range []int{1, 0} { // twice changes nothing
		if n, err := c2.Import(ctx, b.Bytes()); err != nil || n != want {
			t.Fatalf("round %d: %d, %v", i, n, err)
		}
	}
	got, err := c2.Store.Conv(ctx, cv.ID)
	if err != nil || got.ProjectID != pr || len(got.Skills) != 1 {
		t.Errorf("%+v %v", got, err)
	}
	p, _ := c2.Store.Project(ctx, pr)
	if !p.Alone || len(p.Files) != 1 || string(c2.Store.fileBytes(p.Files[0])) != "the hull plan" {
		t.Errorf("%+v", p)
	}
	rows, err := c2.Store.ReadCanvas(ctx, a.ID, "SELECT x FROM t")
	if err != nil || len(rows.Rows) != 1 {
		t.Errorf("%+v %v", rows, err)
	}
	notes, _ := c2.Store.Comments(ctx, a.ID)
	tasks, _ := c2.Store.Schedules(ctx)
	ms, _ := c2.Store.MemoriesIn(ctx, pr)
	cs, _ := c2.Store.Connectors(ctx)
	if len(notes) != 1 || len(tasks) != 1 || tasks[0].Day != 3 || len(ms) != 1 || len(cs) != 1 || cs[0].Enabled || cs[0].Auth != "" {
		t.Errorf("%+v %+v %+v %+v", notes, tasks, ms, cs)
	}
}

func TestLibrary(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	f, _ := c.Attach(ctx, "plan.txt", []byte("the hull plan"))
	pr, _ := c.Store.SaveProject(ctx, Project{Name: "Boats"})
	g, err := c.SaveAsSource(ctx, pr, "", "Teak lasts longest.\n\nIt does.")
	if err != nil || g.Name != "Teak lasts longest. It does.md" {
		t.Fatal(g, err)
	}
	cv, _ := c.Send(ctx, Ask{Text: "look", Files: []string{f.ID}})
	wait(t, c, cv.ID)
	l, more, err := c.Store.Library(ctx, "", "")
	if err != nil || more || len(l) != 2 {
		t.Fatal(l, err)
	}
	if l, _, _ = c.Store.Library(ctx, "hull", ""); len(l) != 1 || len(l[0].Uses) != 1 || l[0].Uses[0].ID != cv.ID {
		t.Errorf("%+v", l)
	}
	if n, size, db := c.Store.Storage(ctx); n != 2 || size == 0 || db == 0 {
		t.Error(n, size, db)
	}
	_ = c.Store.Lock(ctx, cv.ID, true)
	if l, _, _ = c.Store.Library(ctx, "hull", ""); len(l) != 0 {
		t.Error("a locked chat's file is listed")
	}
	if err := c.Store.DeleteFile(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := c.Store.Messages(ctx, cv.ID); len(all) != 2 || len(c.Store.Files(ctx, all[0].Files)) != 0 {
		t.Error("the message should stay, without the file")
	}
}

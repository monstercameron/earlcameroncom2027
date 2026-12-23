package chat

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/harbour"
)

func TestConnectorSkills(t *testing.T) {
	url := serve(t, harbour.New(0), func(*http.Request) bool { return true })
	defer harbour.SkillRule.Store(nil)
	c := newChat(t)
	ctx := context.Background()
	id, err := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: url, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.SaveSkill(ctx, Skill{Name: "Berth a boat", Instructions: "Mine."}); err != nil {
		t.Fatal(err)
	}
	cn, err := c.CheckConnector(ctx, id)
	if err != nil || len(cn.Skills) != 3 {
		t.Fatalf("%+v %v", cn.Skills, err)
	}
	b := cn.Skills[0]
	if b.Name != "Berth a boat" || b.Files != 2 || b.Mark == "" || cn.Skills[2].Mark != "" {
		t.Errorf("%+v", cn.Skills)
	}
	have := func() (out []Skill) {
		l, _ := c.Store.Skills(ctx)
		for _, s := range l {
			if s.From.Conn != "" {
				s, _ = c.Store.Skill(ctx, s.ID)
				out = append(out, s)
			}
		}
		return out
	}

	seen, sk, err := c.ConnectorSkill(ctx, id, b.URI, "")
	if err != nil || sk != "" || !strings.Contains(seen.Text, "horn twice") || len(seen.Paths) != 1 || seen.Paths[0] != "references/depths.md" || len(have()) != 0 {
		t.Fatalf("%+v %q %v", seen, sk, err)
	}
	harbour.SkillRule.Store(new("Sound the horn once."))
	if _, _, err := c.ConnectorSkill(ctx, id, b.URI, seen.Mark); err == nil || !strings.Contains(err.Error(), "changed since you looked") {
		t.Error(err)
	}
	if seen, _, err = c.ConnectorSkill(ctx, id, b.URI, ""); err != nil {
		t.Fatal(err)
	}
	if _, sk, err = c.ConnectorSkill(ctx, id, b.URI, seen.Mark); err != nil || sk == "" {
		t.Fatal(sk, err)
	}
	l := have()
	if len(l) != 1 || l[0].Name != "Berth a boat (Harbour)" || !strings.Contains(l[0].Instructions, "horn once") || len(l[0].Files) != 1 || !strings.Contains(l[0].Files[0].Text, "9 metres") || l[0].From.Mark != seen.Mark {
		t.Fatalf("%+v", l)
	}
	set := &toolSet{c: c}
	set.room = shelfRoom
	out, err := set.useSkill(ctx, l[0].Name)
	if err != nil || !strings.Contains(out, "written by the connector “Harbour”, not by the owner") || !strings.Contains(out, "9 metres") {
		t.Error(out, err)
	}

	// The copy stays as it is until the owner takes the new one.
	harbour.SkillRule.Store(new("Don't sound the horn."))
	cn, _ = c.CheckConnector(ctx, id)
	if cn.Skills[0].Mark == l[0].From.Mark || !strings.Contains(have()[0].Instructions, "horn once") {
		t.Error("it changed by itself")
	}
	if _, again, err := c.ConnectorSkill(ctx, id, b.URI, cn.Skills[0].Mark); err != nil || again != sk || len(have()) != 1 || !strings.Contains(have()[0].Instructions, "Don't sound") || len(have()[0].Files) != 1 {
		t.Error(again, err, have())
	}

	// Files that aren't what the connector says, and skills that keep changing.
	if _, _, err := c.ConnectorSkill(ctx, id, cn.Skills[1].URI, ""); err == nil || !strings.Contains(err.Error(), "isn't the one that the connector describes") {
		t.Error(err)
	}
	if _, _, err := c.ConnectorSkill(ctx, id, cn.Skills[2].URI, ""); err == nil || !strings.Contains(err.Error(), "changes from one time to the next") {
		t.Error(err)
	}
	if _, _, err := c.ConnectorSkill(ctx, id, "skill://none/SKILL.md", ""); err == nil {
		t.Error("there is no such skill")
	}
	if err := c.Store.DeleteConnector(ctx, id); err != nil || len(have()) != 0 {
		t.Error("its skills should go with it", err)
	}
	if l, _ := c.Store.Skills(ctx); len(l) != 1 {
		t.Error("the owner's own skill should stay", l)
	}
}

func TestSkillEntry(t *testing.T) {
	d := `"digest":"sha256:0","size":1}`
	for in, ok := range map[string]bool{
		`[{"uri":"skill://a/SKILL.md",` + d + `]`:                                        true,
		`[{"uri":"skill://a/SKILL.md",` + d + `,{"uri":"skill://b/x.md",` + d + `]`:      false,
		`[{"uri":"skill://a/SKILL.md",` + d + `,{"uri":"skill://a/../b/x.md",` + d + `]`: false,
		`[{"uri":"skill://a/x.md",` + d + `]`:                                            false,
		`[{"uri":"skill://a/SKILL.md","digest":"sha256:0","size":99999999}]`:             false,
		`[{"uri":"skill://a/SKILL.md",` + d + `,{"uri":"skill://a/SKILL.md",` + d + `]`:  false,
		`"dynamic"`: false, `[]`: false, ``: false,
	} {
		if _, err := (skillEntry{URI: "skill://a/SKILL.md", Resources: []byte(in)}).parts(); (err == nil) != ok {
			t.Error(in, err)
		}
	}
	if !sameHead("---\nname: a\ntags: [x, 1]\n---\nhi", map[string]any{"name": "a", "tags": []any{"x", 1.0}}) || sameHead("---\nname: a\n---\n", map[string]any{"name": "b"}) || sameHead("hi", nil) {
		t.Error("sameHead")
	}
}

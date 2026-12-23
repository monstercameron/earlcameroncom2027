package chat

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOrder(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	s, now := c.Store, time.Now()
	s.now = func() time.Time { now = now.Add(time.Second); return now }
	p, _ := s.SaveProject(ctx, Project{Name: "P"})
	ids := map[string]string{}
	for _, n := range []string{"a", "b", "c", "d"} {
		v, err := s.SaveConv(ctx, Conv{Title: n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v.ID
	}
	see := func(f Filter) string {
		t.Helper()
		out, after := "", ""
		for { // a chat at a time, to try the pages too
			l, more, err := s.Convs(ctx, f, after, 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range l {
				out, after = out+v.Title, v.ID
			}
			if !more {
				return out
			}
		}
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, not %s", what, got, want)
		}
	}
	in := Filter{Project: p, Placed: true}
	for _, n := range []string{"a", "b", "c"} {
		if err := s.Move(ctx, ids[n], p); err != nil {
			t.Fatal(err)
		}
	}
	want("the latest first", see(in), "cba")
	want("those in no project", see(Filter{Loose: true}), "d")
	want("all of them", see(Filter{}), "dcba")
	put := func(n, group, by string) {
		t.Helper()
		if err := s.Place(ctx, ids[n], group, by); err != nil {
			t.Error(err)
		}
	}
	put("a", "project:"+p, "before:"+ids["b"])
	want("a up", see(in), "cab")
	put("c", "project:"+p, "after:"+ids["b"])
	want("c to the end", see(in), "abc")
	put("d", "project:"+p, "after:"+ids["a"])
	want("d joins", see(in), "adbc")
	e, _ := s.SaveConv(ctx, Conv{Title: "e", ProjectID: p})
	want("a new one is on top", see(in), "eadbc")
	put("b", "pinned", "")
	put("a", "pinned", "after:"+ids["b"])
	want("pinned, in order, though in a project", see(Filter{Loose: true}), "ba")
	put("a", "pinned", "before:"+ids["b"])
	want("and turned round", see(Filter{Loose: true}), "ab")
	if err := s.Unplace(ctx, p); err != nil || see(in) != "edcba" {
		t.Error(err, see(in))
	}
	if err := s.Move(ctx, ids["d"], ""); err != nil || see(in) != "ecba" {
		t.Error(err, see(in))
	}
	for _, bad := range []string{"", "project:", "project:none", "chats"} {
		if s.Place(ctx, ids["d"], bad, "") == nil {
			t.Error("placed in", bad)
		}
	}
	if s.Place(ctx, "none", "pinned", "") == nil {
		t.Error("placed a chat that isn't there")
	}
	q, _ := s.SaveProject(ctx, Project{Name: "Q"})
	r, _ := s.SaveProject(ctx, Project{Name: "R"})
	names := func() string {
		l, _ := s.Projects(ctx)
		var out []string
		for _, v := range l {
			out = append(out, v.Name)
		}
		return strings.Join(out, "")
	}
	want("projects", names(), "RQP")
	if err := s.Place(ctx, r, "projects", "after:"+p); err != nil || names() != "QPR" {
		t.Error(err, names())
	}
	_ = s.ProjectFlag(ctx, q, "pinned", true)
	if err := s.Place(ctx, r, "projects", "before:"+q); err != nil || names() != "RQP" {
		t.Error(err, names())
	}
	if l, _ := s.Projects(ctx); !slices.ContainsFunc(l, func(v Project) bool { return v.ID == r && v.Pinned }) {
		t.Error("one put above a pinned project is pinned too")
	}
	_ = e
}

//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
)

// Skills travel as folders with a SKILL.md, the form Claude and others use:
// a name and a description between two lines of ---, then the instructions.
// Other files in the folder belong to the skill.

// SkillMD writes a skill's SKILL.md.
func SkillMD(s Skill) string {
	line := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	return "---\nname: " + slugify(s.Name) + "\ntitle: " + line(s.Name) + "\ndescription: " + line(s.About) + "\n---\n\n" + strings.TrimSpace(s.Instructions) + "\n"
}

// readSkill reads a SKILL.md. Only plain values and folded blocks are
// understood; other settings are passed over.
func readSkill(src string) (Skill, bool) {
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r\n", "\n")
	head, body, ok := strings.Cut(strings.TrimPrefix(src, "---\n"), "\n---")
	if !ok || !strings.HasPrefix(src, "---\n") {
		return Skill{}, false
	}
	vals, key := map[string]string{}, ""
	for _, l := range strings.Split(head, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && l != "" && l[0] != ' ' && l[0] != '\t' && l[0] != '#' {
			key = strings.TrimSpace(k)
			if v = strings.TrimSpace(v); slices.Contains([]string{">", "|", ">-", "|-"}, v) {
				v = ""
			}
			vals[key] = strings.Trim(v, `"'`)
		} else if key != "" && strings.TrimSpace(l) != "" {
			vals[key] = strings.TrimSpace(vals[key] + " " + strings.TrimSpace(l))
		}
	}
	name := vals["title"]
	if name == "" {
		name = strings.ReplaceAll(vals["name"], "-", " ")
	}
	if name == "" {
		return Skill{}, false
	}
	r := []rune(name)
	name = strings.ToUpper(string(r[:1])) + string(r[1:])
	return Skill{Name: clip(name, 80), About: clip(vals["description"], 1000), Instructions: strings.TrimSpace(strings.TrimLeft(body, "-"))}, true
}

// ErrNotSkill is returned for a file that holds no skill.
var ErrNotSkill = errors.New("chat: there is no SKILL.md with a name in that file")

// ImportSkills adds the skills in a SKILL.md, or in a zip of folders that
// have one. A skill with the same name is replaced.
func (c *Chat) ImportSkills(ctx context.Context, data []byte) ([]string, error) {
	type found struct {
		Skill
		dir   string
		files []*zip.File
	}
	var all []found
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		sk, ok := readSkill(string(data))
		if !ok {
			return nil, ErrNotSkill
		}
		all = append(all, found{Skill: sk})
	} else {
		if len(z.File) > 2000 {
			return nil, errors.New("chat: that zip holds too many files")
		}
		for _, f := range z.File {
			if !strings.EqualFold(path.Base(f.Name), "SKILL.md") {
				continue
			}
			b, err := unzip(f, 1<<20)
			if err != nil {
				return nil, err
			}
			if sk, ok := readSkill(string(b)); ok {
				all = append(all, found{Skill: sk, dir: path.Dir(f.Name)})
			}
		}
		for _, f := range z.File {
			for i := range all {
				in := all[i].dir == "." || strings.HasPrefix(f.Name, all[i].dir+"/")
				if in && !f.FileInfo().IsDir() && !strings.EqualFold(path.Base(f.Name), "SKILL.md") && !strings.HasPrefix(path.Base(f.Name), ".") {
					all[i].files = append(all[i].files, f)
				}
			}
		}
	}
	if len(all) == 0 {
		return nil, ErrNotSkill
	}
	old, err := c.Store.Skills(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, s := range all {
		if i := slices.IndexFunc(old, func(o Skill) bool { return strings.EqualFold(o.Name, s.Name) }); i >= 0 {
			o, err := c.Store.Skill(ctx, old[i].ID)
			if err != nil {
				return names, err
			}
			for _, f := range o.Files {
				if err := c.Store.SkillFile(ctx, o.ID, f.ID, false); err != nil {
					return names, err
				}
			}
			o.About, o.Instructions = s.About, s.Instructions
			s.Skill = o
		}
		id, err := c.Store.SaveSkill(ctx, s.Skill)
		if err != nil {
			return names, err
		}
		names = append(names, s.Name)
		for _, f := range s.files[:min(len(s.files), 40)] {
			b, err := unzip(f, MaxFile)
			if err != nil {
				return names, err
			}
			v, err := c.Attach(ctx, strings.TrimPrefix(f.Name, s.dir+"/"), b)
			if errors.Is(err, ErrFileKind) {
				continue // a font, say: nothing Glimmer could do with it
			} else if err != nil {
				return names, err
			}
			if err := c.Store.SkillFile(ctx, id, v.ID, true); err != nil {
				return names, err
			}
		}
	}
	return names, nil
}

func unzip(f *zip.File, most int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, most+1))
	if err == nil && int64(len(b)) > most {
		err = errors.New("chat: " + path.Base(f.Name) + " is too big")
	}
	return b, err
}

// ZipSkills writes skills as folders in a zip; no ids means all of them.
func (c *Chat) ZipSkills(ctx context.Context, w io.Writer, ids ...string) error {
	if len(ids) == 0 {
		all, err := c.Store.Skills(ctx)
		if err != nil {
			return err
		}
		for _, s := range all {
			ids = append(ids, s.ID)
		}
	}
	z := zip.NewWriter(w)
	for _, id := range ids {
		s, err := c.Store.Skill(ctx, id)
		if err != nil {
			return err
		}
		dir := slugify(s.Name)
		if dir == "" {
			dir = "skill-" + s.ID
		}
		out, err := z.Create(dir + "/SKILL.md")
		if err != nil {
			return err
		}
		if _, err := io.WriteString(out, SkillMD(s)); err != nil {
			return err
		}
		for i, f := range s.Files {
			b, err := os.ReadFile(c.Store.Blob(f))
			if err != nil {
				continue
			}
			name := path.Clean("/" + f.Name)[1:]
			if slices.ContainsFunc(s.Files[:i], func(o File) bool { return o.Name == f.Name }) {
				name = fmt.Sprint(i+1, "-", name)
			}
			if out, err = z.Create(dir + "/" + name); err == nil {
				_, err = out.Write(b)
			}
			if err != nil {
				return err
			}
		}
	}
	return z.Close()
}

// skillsFor are the skills Glimmer may pick up by itself in a conversation:
// those that are switched on in general but not already on there.
func (c *Chat) skillsFor(ctx context.Context, cv Conv) []Skill {
	all, _ := c.Store.Skills(ctx)
	return slices.DeleteFunc(all, func(s Skill) bool { return s.Off || slices.Contains(cv.Skills, s.ID) })
}

// useSkill is what the model reads when it picks a skill up.
func (t *toolSet) useSkill(ctx context.Context, name string) (string, error) {
	for _, s := range t.c.skillsFor(ctx, t.conv) {
		if !strings.EqualFold(s.Name, name) && slugify(s.Name) != slugify(name) {
			continue
		}
		s, err := t.c.Store.Skill(ctx, s.ID)
		if err != nil {
			return "", err
		}
		t.used.Skills = append(t.used.Skills, s.Name)
		out := "Follow these instructions for this request:\n\n" + t.c.Store.origin(ctx, s) + s.Instructions + "\n\n"
		for _, f := range s.Files {
			t.files = append(t.files, f)
			if f.Image {
				t.pics = append(t.pics, t.c.picture(ctx, f.ID)...)
				continue
			}
			out += t.showFile(f)
		}
		return out, nil
	}
	return "", errors.New("there is no skill with that name")
}

// saveSkill makes a skill, or changes the one with that name.
func (t *toolSet) saveSkill(ctx context.Context, name, about, instructions string) (string, error) {
	name = clip(strings.TrimSpace(name), 80)
	if name == "" || strings.TrimSpace(instructions) == "" {
		return "", errors.New("a skill needs a name and instructions")
	}
	all, err := t.c.Store.Skills(ctx)
	if err != nil {
		return "", err
	}
	s, did := Skill{Name: name}, "saved"
	if i := slices.IndexFunc(all, func(o Skill) bool { return strings.EqualFold(o.Name, name) }); i >= 0 {
		s, did = all[i], "changed"
	}
	s.Instructions = instructions
	if about != "" {
		s.About = clip(about, 1000)
	}
	if _, err := t.c.Store.SaveSkill(ctx, s); err != nil {
		return "", err
	}
	t.c.Tell(Event{Kind: "shelf"})
	return "The skill “" + s.Name + "” is " + did + ". The owner can see and change it under Skills.", nil
}

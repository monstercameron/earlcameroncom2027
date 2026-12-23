//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type row = scanner

func ms(v int64) time.Time { return time.UnixMilli(v).UTC() }

// ---- Projects and skills -------------------------------------------------

type Project struct {
	ID, Name, Instructions string
	About, Icon, Hue       string
	Pinned, Archived       bool
	Alone                  bool // it keeps its own memories, apart from the rest
	Files                  []File
	Chats                  int
	Created, Updated       time.Time
}

const projectCols = `id, name, instructions, created_at, updated_at, about, icon, hue, pinned, archived, alone`

func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	return list(ctx, s, func(r row) (Project, error) {
		var p Project
		var cr, up int64
		err := r.Scan(&p.ID, &p.Name, &p.Instructions, &cr, &up, &p.About, &p.Icon, &p.Hue, &p.Pinned, &p.Archived, &p.Alone, &p.Chats)
		p.Created, p.Updated = ms(cr), ms(up)
		return p, err
	}, `SELECT `+projectCols+`, (SELECT COUNT(*) FROM conversations c WHERE c.project_id = p.id AND c.temporary = 0) FROM projects p ORDER BY place, updated_at DESC`)
}

func (s *Store) Project(ctx context.Context, id string) (Project, error) {
	var p Project
	var cr, up int64
	err := s.db.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE id = ?`, id).Scan(&p.ID, &p.Name, &p.Instructions, &cr, &up, &p.About, &p.Icon, &p.Hue, &p.Pinned, &p.Archived, &p.Alone)
	if _, err := one(0, err); err != nil {
		return p, err
	}
	p.Created, p.Updated = ms(cr), ms(up)
	p.Files, err = list(ctx, s, scanFile, `SELECT f.id, f.hash, f.name, f.mime, f.size, f.image, f.text, f.pages, f.origin FROM files f JOIN project_files pf ON pf.file_id = f.id WHERE pf.project_id = ? ORDER BY f.created_at`, id)
	return p, err
}

func (s *Store) SaveProject(ctx context.Context, p Project) (string, error) {
	if p.ID == "" {
		p.ID = newID()
	}
	now := s.now().UnixMilli()
	return p.ID, s.exec(ctx, `INSERT INTO projects (`+projectCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, instructions = excluded.instructions, updated_at = excluded.updated_at,
		about = excluded.about, icon = excluded.icon, hue = excluded.hue, alone = excluded.alone`,
		p.ID, p.Name, p.Instructions, now, now, p.About, p.Icon, p.Hue, p.Pinned, p.Archived, p.Alone)
}

// ProjectFlag pins or archives a project; what is never user input.
func (s *Store) ProjectFlag(ctx context.Context, id, what string, on bool) error {
	return s.exec(ctx, `UPDATE projects SET `+what+` = ? WHERE id = ?`, on, id)
}

// DeleteProject removes a project; its chats stay, outside any project.
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM projects WHERE id = ?`, id)
}

func (s *Store) ProjectFile(ctx context.Context, project, file string, add bool) error {
	if add {
		return s.exec(ctx, `INSERT OR IGNORE INTO project_files (project_id, file_id) VALUES (?, ?)`, project, file)
	}
	return s.exec(ctx, `DELETE FROM project_files WHERE project_id = ? AND file_id = ?`, project, file)
}

// Skill is a saved way of working: instructions, files and conversation
// starters. ChatGPT calls these GPTs.
type Skill struct {
	ID, Name, About, Instructions, Effort string
	Starters, OffTools                    []string
	Hue                                   int
	Off                                   bool // Glimmer doesn't pick it up by itself
	Files                                 []File
	From                                  SkillFrom
	Created, Updated                      time.Time
}

const skillCols = `id, name, about, instructions, starters, off_tools, effort, hue, off, created_at, updated_at`

func scanSkill(r row) (Skill, error) {
	var a Skill
	var st, off string
	var cr, up int64
	err := r.Scan(&a.ID, &a.Name, &a.About, &a.Instructions, &st, &off, &a.Effort, &a.Hue, &a.Off, &cr, &up, &a.From.Conn, &a.From.URI, &a.From.Mark)
	_ = json.Unmarshal([]byte(st), &a.Starters)
	_ = json.Unmarshal([]byte(off), &a.OffTools)
	a.Created, a.Updated = ms(cr), ms(up)
	return a, err
}

func (s *Store) Skills(ctx context.Context) ([]Skill, error) {
	return list(ctx, s, scanSkill, `SELECT `+skillCols+`, conn_id, uri, mark FROM skills ORDER BY name COLLATE NOCASE`)
}

func (s *Store) Skill(ctx context.Context, id string) (Skill, error) {
	a, err := one(scanSkill(s.db.QueryRowContext(ctx, `SELECT `+skillCols+`, conn_id, uri, mark FROM skills WHERE id = ?`, id)))
	if err != nil {
		return a, err
	}
	a.Files, err = list(ctx, s, scanFile, `SELECT f.id, f.hash, f.name, f.mime, f.size, f.image, f.text, f.pages, f.origin FROM files f JOIN skill_files af ON af.file_id = f.id WHERE af.skill_id = ? ORDER BY f.created_at`, id)
	return a, err
}

func (s *Store) SaveSkill(ctx context.Context, a Skill) (string, error) {
	if a.ID == "" {
		a.ID = newID()
	}
	if a.Starters == nil {
		a.Starters = []string{}
	}
	if a.OffTools == nil {
		a.OffTools = []string{}
	}
	now := s.now().UnixMilli()
	return a.ID, s.exec(ctx, `INSERT INTO skills (`+skillCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, about=excluded.about, instructions=excluded.instructions, starters=excluded.starters,
		off_tools=excluded.off_tools, effort=excluded.effort, hue=excluded.hue, off=excluded.off, updated_at=excluded.updated_at`,
		a.ID, a.Name, a.About, a.Instructions, toJSON(a.Starters), toJSON(a.OffTools), a.Effort, a.Hue, a.Off, now, now)
}

func (s *Store) DeleteSkill(ctx context.Context, id string) error {
	return errors.Join(s.exec(ctx, `DELETE FROM skills WHERE id = ?`, id),
		s.exec(ctx, `UPDATE conversations SET skills = (SELECT json_group_array(value) FROM json_each(skills) WHERE value != ?1) WHERE instr(skills, ?1) > 0`, id))
}

func (s *Store) SkillFile(ctx context.Context, skill, file string, add bool) error {
	if add {
		return s.exec(ctx, `INSERT OR IGNORE INTO skill_files (skill_id, file_id) VALUES (?, ?)`, skill, file)
	}
	return s.exec(ctx, `DELETE FROM skill_files WHERE skill_id = ? AND file_id = ?`, skill, file)
}

// ---- Styles and prompts ------------------------------------------------------

// Snippet is a named piece of text: a writing style or a saved prompt.
type Snippet struct{ ID, Name, Text string }

func scanSnippet(r row) (Snippet, error) {
	var v Snippet
	return v, r.Scan(&v.ID, &v.Name, &v.Text)
}

func (s *Store) Styles(ctx context.Context) ([]Snippet, error) {
	return list(ctx, s, scanSnippet, `SELECT id, name, prompt FROM styles ORDER BY name COLLATE NOCASE`)
}

func (s *Store) Prompts(ctx context.Context) ([]Snippet, error) {
	return list(ctx, s, scanSnippet, `SELECT id, name, text FROM prompts ORDER BY name COLLATE NOCASE`)
}

func (s *Store) SaveStyle(ctx context.Context, v Snippet) (string, error) {
	if v.ID == "" {
		v.ID = newID()
	}
	return v.ID, s.exec(ctx, `INSERT INTO styles (id, name, prompt, created_at) VALUES (?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, prompt=excluded.prompt`, v.ID, v.Name, v.Text, s.now().UnixMilli())
}

func (s *Store) SavePrompt(ctx context.Context, v Snippet) (string, error) {
	if v.ID == "" {
		v.ID = newID()
	}
	return v.ID, s.exec(ctx, `INSERT INTO prompts (id, name, text, created_at) VALUES (?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, text=excluded.text`, v.ID, v.Name, v.Text, s.now().UnixMilli())
}

func (s *Store) DeleteStyle(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM styles WHERE id = ?`, id)
}

func (s *Store) DeletePrompt(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM prompts WHERE id = ?`, id)
}

// ---- Shares ----------------------------------------------------------------------

type Share struct {
	Token, Kind, Ref, Title string
	Snapshot                string
	Created                 time.Time
}

func (s *Store) AddShare(ctx context.Context, v Share) (string, error) {
	v.Token = newID() + newID()
	return v.Token, s.exec(ctx, `INSERT INTO shares (token, kind, ref, title, snapshot, created_at) VALUES (?,?,?,?,?,?)`, v.Token, v.Kind, v.Ref, v.Title, v.Snapshot, s.now().UnixMilli())
}

func scanShare(r row) (Share, error) {
	var v Share
	var at int64
	err := r.Scan(&v.Token, &v.Kind, &v.Ref, &v.Title, &v.Snapshot, &at)
	v.Created = ms(at)
	return v, err
}

func (s *Store) Share(ctx context.Context, token string) (Share, error) {
	return one(scanShare(s.db.QueryRowContext(ctx, `SELECT token, kind, ref, title, snapshot, created_at FROM shares WHERE token = ?`, token)))
}

func (s *Store) Shares(ctx context.Context) ([]Share, error) {
	return list(ctx, s, scanShare, `SELECT token, kind, ref, title, '', created_at FROM shares ORDER BY created_at DESC`)
}

func (s *Store) DeleteShare(ctx context.Context, token string) error {
	return s.exec(ctx, `DELETE FROM shares WHERE token = ?`, token)
}

// ---- Connectors and push -------------------------------------------------------

// DeleteConnector takes the skills it gave with it.
func (s *Store) DeleteConnector(ctx context.Context, id string) error {
	all, err := s.Skills(ctx)
	for _, v := range all {
		if v.From.Conn == id && id != "" {
			err = errors.Join(err, s.DeleteSkill(ctx, v.ID))
		}
	}
	return errors.Join(err, s.exec(ctx, `DELETE FROM connectors WHERE id = ?`, id))
}

func (s *Store) AddPush(ctx context.Context, endpoint, data string) error {
	return s.exec(ctx, `INSERT INTO push_subs (endpoint, data, created_at) VALUES (?,?,?) ON CONFLICT(endpoint) DO UPDATE SET data = excluded.data`, endpoint, data, s.now().UnixMilli())
}

func (s *Store) DeletePush(ctx context.Context, endpoint string) error {
	return s.exec(ctx, `DELETE FROM push_subs WHERE endpoint = ?`, endpoint)
}

func (s *Store) PushSubs(ctx context.Context) ([]string, error) {
	return list(ctx, s, func(r row) (string, error) { var v string; return v, r.Scan(&v) }, `SELECT data FROM push_subs`)
}

package chat

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

// The owner's own order of pinned chats, of the chats in a project, and of
// the projects.

// Place puts a chat among the pinned ones, group "pinned", or in a project,
// group "project:" and its ID; or a project among the others, group
// "projects". by says where: "before:" or "after:" and the ID of another.
func (s *Store) Place(ctx context.Context, id, group, by string) error {
	table, col, set, where := "conversations", "place", "project_id = ?", "project_id = ?"
	kind, project, _ := strings.Cut(group, ":")
	puts, of := any(project), any(project)
	switch {
	case kind == "project" && project != "":
	case group == "pinned":
		col, set, where = "pin_place", "pinned = ?", "pinned = ?"
		puts, of = 1, 1
	case group == "projects": // next to a pinned one it is pinned too
		_, other, _ := strings.Cut(by, ":")
		table, set, where = "projects", "pinned = COALESCE((SELECT pinned FROM projects WHERE id = ?), pinned)", "archived = ?"
		puts, of = other, 0
	default:
		return ErrNotFound
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE `+table+` SET `+set+` WHERE id = ?`, puts, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM `+table+` WHERE `+where+` ORDER BY `+col+`, updated_at DESC, id DESC`, of)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				return err
			}
			ids = append(ids, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for i, v := range placed(ids, id, by) {
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET `+col+` = ? WHERE id = ?`, i+1, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// placed is ids with id moved to where by says, or to the front.
func placed(ids []string, id, by string) []string {
	ids = slices.DeleteFunc(slices.Clone(ids), func(v string) bool { return v == id })
	side, other, _ := strings.Cut(by, ":")
	at := slices.Index(ids, other)
	if at < 0 {
		at = 0
	} else if side == "after" {
		at++
	}
	return slices.Insert(ids, at, id)
}

// Unplace forgets the order given to a project's chats: the latest come
// first again.
func (s *Store) Unplace(ctx context.Context, project string) error {
	return s.exec(ctx, `UPDATE conversations SET place = 0 WHERE project_id = ?`, project)
}

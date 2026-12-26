//go:build !js || !wasm

package jobs

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ResumeReference names the résumé a check used, so a caller can show Earl which
// text a form was compared with.
type ResumeReference struct {
	JobID      int64  `json:"jobId,omitempty"`
	DocumentID int64  `json:"documentId,omitempty"`
	Title      string `json:"title"`
	Base       bool   `json:"base,omitempty"` // the base résumé, not one written for the job

	text string
}

// resumeReference finds the résumé to compare with: the given document, else the
// job's newest saved résumé, else the base résumé.
func (s *Store) resumeReference(ctx context.Context, jobID, documentID int64) (ResumeReference, Profile, error) {
	fail := func(err error) (ResumeReference, Profile, error) { return ResumeReference{}, Profile{}, err }
	if jobID < 0 || documentID < 0 {
		return fail(InputError("Choose a job or a saved résumé."))
	}
	db := s.conn()
	if jobID > 0 {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT 1 FROM jobs WHERE id=?`, jobID).Scan(&n); errors.Is(err, sql.ErrNoRows) {
			return fail(ErrNotFound)
		} else if err != nil {
			return fail(err)
		}
	}
	ref := ResumeReference{JobID: jobID}
	row := db.QueryRowContext(ctx, `SELECT a.job_id, d.id, d.title, d.content, d.kind FROM application_documents d
		JOIN applications a ON a.id=d.application_id
		WHERE CASE WHEN ?1>0 THEN d.id=?1 ELSE a.job_id=?2 AND d.kind='Resume' AND trim(d.content)!='' END
		ORDER BY d.updated_at DESC, d.id DESC LIMIT 1`, documentID, jobID)
	var owner int64
	var kind string
	err := row.Scan(&owner, &ref.DocumentID, &ref.Title, &ref.text, &kind)
	switch {
	case errors.Is(err, sql.ErrNoRows) && documentID > 0:
		return fail(ErrNotFound)
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return fail(err)
	case jobID > 0 && owner != jobID:
		return fail(ErrNotFound)
	case kind != "Resume":
		return fail(InputError("That document is a cover letter. Choose a résumé."))
	default:
		ref.JobID = owner
	}
	p, err := s.ReadProfile(ctx)
	if err != nil {
		return fail(err)
	}
	if ref.DocumentID == 0 {
		ref.Base, ref.Title, ref.text = true, "Base résumé", p.BaseResume
		if strings.TrimSpace(ref.text) == "" {
			ref.Title, ref.text = "Résumé made from the profile", p.GeneratedText
		}
	}
	if strings.TrimSpace(ref.text) == "" {
		return fail(InputError("There is no résumé text to compare with yet."))
	}
	return ref, p, nil
}

// reviewDay is the calendar day a date-dependent check runs on.
func reviewDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

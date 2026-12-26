//go:build !js || !wasm

package jobs

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LinkedJob names a job another record belongs to.
type LinkedJob struct {
	JobID   int64  `json:"jobId"`
	Company string `json:"company"`
	Title   string `json:"title"`
	Status  string `json:"status,omitempty"`
}

// The states of an application that is not sent yet.
const (
	ReadinessReady        = "ready"
	ReadinessNeedsAnswers = "needs_answers"
	ReadinessBlocked      = "blocked" // something to settle in the browser first
)

// ReadinessItem is one unsubmitted job and what stands in its way.
type ReadinessItem struct {
	JobID           int64    `json:"jobId"`
	Company         string   `json:"company"`
	Title           string   `json:"title"`
	Status          string   `json:"status"`
	Priority        string   `json:"priority,omitempty"`
	HasScore        bool     `json:"hasScore"`
	Score           int      `json:"score"`
	Deadline        string   `json:"deadline,omitempty"`
	FormURL         string   `json:"formUrl"` // the employer's form, or else the posting
	State           string   `json:"state"`
	Reasons         []string `json:"reasons,omitempty"`
	Blocks          []string `json:"blocks,omitempty"` // what kind each of the first Reasons is: Block…
	OpenQuestions   []string `json:"openQuestions,omitempty"`
	AnswersComplete bool     `json:"answersComplete"`
	DuplicateJobIDs []int64  `json:"duplicateJobIds,omitempty"`
	RecordedForm    string   `json:"-"` // the form address as it was written down, "" when FormURL is the posting
}

// What stands in the way of an application, by how it is settled.
const (
	BlockClosed    = "closed"    // the posting is gone
	BlockDeadline  = "deadline"  // applications have closed
	BlockVerify    = "verify"    // nobody knows whether the posting is open
	BlockDuplicate = "duplicate" // another job leads to the same form
	BlockAction    = "action"    // something left to do on the form
)

func (it *ReadinessItem) block(kind, why string) {
	it.Blocks, it.Reasons = append(it.Blocks, kind), append(it.Reasons, why)
}

// notPursued is true of a lead that was dismissed and never applied to. An
// application to its form does not come second to anything.
const notPursued = `(EXISTS(SELECT 1 FROM job_dismissals dm WHERE dm.job_id=j.id) AND COALESCE(NULLIF(trim(a.applied_date),''), NULLIF(trim(j.applied_date),''), '')=''
	AND COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research') IN ('Research','Interested','Preparing'))`

// JobNames returns the names and stages of the jobs with these IDs, by company
// and title, or those of every job when there are none.
func (s *Store) JobNames(ctx context.Context, ids ...int64) ([]LinkedJob, error) {
	out, only, args := []LinkedJob{}, "", make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	if len(ids) > 0 {
		only = "WHERE j.id IN (?" + strings.Repeat(",?", len(ids)-1) + ")"
	}
	err := eachRow(ctx, s.conn(), `SELECT j.id, j.company, j.title, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research')
		FROM jobs j LEFT JOIN applications a ON a.job_id=j.id `+only+` ORDER BY j.company COLLATE NOCASE, j.title COLLATE NOCASE, j.id`, func(rows *sql.Rows) error {
		var j LinkedJob
		err := rows.Scan(&j.JobID, &j.Company, &j.Title, &j.Status)
		out = append(out, j)
		return err
	}, args...)
	return out, err
}

// FindJobs names the jobs whose company and title have every word of q, for a
// picker to suggest while someone types. A number also finds the job with that
// ID. A company, if given, keeps to the jobs there, however its name is written
// in capitals. Those in progress come first, then the last changed. more says
// that the limit (30 unless given, 100 at most) left some out.
func (s *Store) FindJobs(ctx context.Context, q, company string, limit int) (found []LinkedJob, more bool, err error) {
	if limit <= 0 {
		limit = 30
	}
	limit = min(limit, 100)
	words := strings.Fields(cutText(cleanText(q), 200))
	words = words[:min(len(words), 8)]
	escape := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	where, args := []string{}, []any{}
	for _, w := range words {
		// LIKE ignores case for ASCII only, so other words are tried as they are
		// usually written.
		forms := []string{w}
		if strings.ContainsFunc(w, func(r rune) bool { return r >= utf8.RuneSelf }) {
			lower := []rune(strings.ToLower(w))
			forms = append(forms, string(lower), strings.ToUpper(w), string(unicode.ToUpper(lower[0]))+string(lower[1:]))
		}
		var or []string
		for _, f := range forms {
			or, args = append(or, `j.company||' '||j.title LIKE ? ESCAPE '\'`), append(args, "%"+escape.Replace(f)+"%")
		}
		if id, err := strconv.ParseInt(strings.TrimPrefix(w, "#"), 10, 64); err == nil {
			or, args = append(or, `j.id=?`), append(args, id)
		}
		where = append(where, "("+strings.Join(or, " OR ")+")")
	}
	found = []LinkedJob{}
	if company = strings.TrimSpace(company); company != "" {
		var names []string // SQLite knows the capitals of ASCII only
		if err := eachRow(ctx, s.conn(), `SELECT DISTINCT company FROM jobs INDEXED BY idx_jobs_names`, func(rows *sql.Rows) error {
			var name string
			err := rows.Scan(&name)
			if strings.EqualFold(strings.TrimSpace(name), company) {
				names, args = append(names, "?"), append(args, name)
			}
			return err
		}); err != nil || len(names) == 0 {
			return found, false, err
		}
		where = append(where, "j.company IN ("+strings.Join(names, ",")+")")
	}
	if len(where) == 0 {
		where = append(where, "1")
	}
	// Left to itself SQLite takes another index when there is no word to look for,
	// and then reads every posting from the disk: ten times slower.
	err = eachRow(ctx, s.conn(), `SELECT j.id, j.company, j.title, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research')
		FROM jobs j INDEXED BY idx_jobs_names LEFT JOIN applications a ON a.job_id=j.id WHERE `+strings.Join(where, " AND ")+`
		ORDER BY CASE WHEN COALESCE(NULLIF(a.status,''), j.status) IN ('Applied','Screening','Interviewing','Offer') THEN 0
			WHEN COALESCE(NULLIF(a.status,''), j.status) IN ('Preparing','Interested') THEN 1 ELSE 2 END,
			max(COALESCE(j.updated_at,''), COALESCE(a.updated_at,'')) DESC, j.id DESC LIMIT ?`, func(rows *sql.Rows) error {
		var j LinkedJob
		err := rows.Scan(&j.JobID, &j.Company, &j.Title, &j.Status)
		found = append(found, j)
		return err
	}, append(args, limit+1)...)
	if len(found) > limit {
		found, more = found[:limit], true
	}
	return found, more, err
}

// DuplicateFormGroup is a set of jobs that lead to the same employer form.
type DuplicateFormGroup struct {
	FormURL string      `json:"formUrl"`
	Jobs    []LinkedJob `json:"jobs"`
}

// ReadinessReport groups the unsubmitted jobs by state, best match first.
type ReadinessReport struct {
	Total          int                  `json:"total"`
	Ready          []ReadinessItem      `json:"ready"`
	NeedsAnswers   []ReadinessItem      `json:"needsAnswers"`
	Blocked        []ReadinessItem      `json:"blocked"`
	DuplicateForms []DuplicateFormGroup `json:"duplicateForms"`
	Counts         ReadinessCounts      `json:"counts"`
}

// ReadinessCounts is how many of each there are, however many are listed.
type ReadinessCounts struct {
	Ready          int `json:"ready"`
	NeedsAnswers   int `json:"needsAnswers"`
	Blocked        int `json:"blocked"`
	DuplicateForms int `json:"duplicateForms"`
}

// Top keeps the first n of each list, and the first 20 jobs of each form. The
// counts still tell the whole number.
func (r ReadinessReport) Top(n int) ReadinessReport {
	r.Ready, r.NeedsAnswers, r.Blocked = r.Ready[:min(n, len(r.Ready))], r.NeedsAnswers[:min(n, len(r.NeedsAnswers))], r.Blocked[:min(n, len(r.Blocked))]
	r.DuplicateForms = slices.Clone(r.DuplicateForms[:min(n, len(r.DuplicateForms))])
	for i, g := range r.DuplicateForms {
		r.DuplicateForms[i].Jobs = g.Jobs[:min(maxTwins, len(g.Jobs))]
	}
	return r
}

// ReadinessQueue sorts the jobs that are not applied to yet by what they need:
// nothing, an answer to a screening question, or something in the browser.
func (s *Store) ReadinessQueue(ctx context.Context) (ReadinessReport, error) {
	rep := ReadinessReport{Ready: []ReadinessItem{}, NeedsAnswers: []ReadinessItem{}, Blocked: []ReadinessItem{}, DuplicateForms: []DuplicateFormGroup{}}
	queue, err := s.TriageQuery(ctx, FilterQuery{})
	if err != nil {
		return rep, err
	}
	db := s.conn()
	forms, actions, checks := map[int64]string{}, map[int64]string{}, map[int64]string{}
	questions, complete := map[int64][]string{}, map[int64]bool{}
	if err := eachRow(ctx, db, `SELECT job_id, trim(form_url), trim(action) FROM form_progress`, func(rows *sql.Rows) error {
		var id int64
		var form, action string
		if err := rows.Scan(&id, &form, &action); err != nil {
			return err
		}
		forms[id], actions[id] = form, action
		return nil
	}); err != nil {
		return rep, err
	}
	// Only a check of the posting's current address says anything about it.
	if err := eachRow(ctx, db, `SELECT c.job_id, c.result FROM posting_checks c JOIN jobs j ON j.id=c.job_id AND j.url=c.posting_url ORDER BY c.id`, func(rows *sql.Rows) error {
		var id int64
		var result string
		if err := rows.Scan(&id, &result); err != nil {
			return err
		}
		checks[id] = result
		return nil
	}); err != nil {
		return rep, err
	}
	if err := eachRow(ctx, db, `SELECT l.job_id, q.prompt FROM job_questions l JOIN screening_questions q ON q.id=l.question_id WHERE trim(q.answer)='' ORDER BY q.prompt, q.id`, func(rows *sql.Rows) error {
		var id int64
		var prompt string
		if err := rows.Scan(&id, &prompt); err != nil {
			return err
		}
		questions[id] = append(questions[id], prompt)
		return nil
	}); err != nil {
		return rep, err
	}
	if err := eachRow(ctx, db, `SELECT job_id FROM application_answer_status WHERE complete=1`, func(rows *sql.Rows) error {
		var id int64
		err := rows.Scan(&id)
		complete[id] = true
		return err
	}); err != nil {
		return rep, err
	}
	dups, err := s.duplicateForms(ctx)
	if err != nil {
		return rep, err
	}

	today := s.todayISO()
	unsent := map[int64]bool{}
	for _, j := range queue.Jobs {
		unsent[j.ID] = true
		it := ReadinessItem{
			JobID: j.ID, Company: j.Company, Title: j.Title, Status: j.Status, Priority: j.Priority,
			HasScore: j.HasScore, Score: j.Score, Deadline: j.Deadline, FormURL: firstNonEmpty(forms[j.ID], j.URL),
			State: ReadinessReady, OpenQuestions: questions[j.ID], AnswersComplete: complete[j.ID], DuplicateJobIDs: dups[j.ID], RecordedForm: forms[j.ID],
		}
		check := checks[j.ID]
		if check == "Closed" || (check == "" && j.PostingState == PostingClosed) {
			it.block(BlockClosed, "Posting closed")
		}
		if d := strings.TrimSpace(j.Deadline); d != "" && validDate(d) && d < today {
			it.block(BlockDeadline, "Application deadline passed")
		}
		if check == "Unverified" || (check == "" && j.PostingState != PostingClosed && j.NeedsCheck) {
			it.block(BlockVerify, "Verify the posting in your browser")
		}
		if len(it.DuplicateJobIDs) > 0 {
			it.block(BlockDuplicate, "Same posting or form as "+jobNumbers(it.DuplicateJobIDs))
		}
		action, recorded := actions[j.ID]
		if !recorded && j.Status == "Preparing" {
			action = strings.TrimSpace(j.NextAction)
		}
		if action != "" {
			it.block(BlockAction, action)
		}
		if len(it.Reasons) > 0 {
			it.State = ReadinessBlocked
		}
		if n := len(it.OpenQuestions); n > 0 {
			it.State = ReadinessNeedsAnswers
			it.Reasons = append(it.Reasons, fmt.Sprintf("%d unanswered screening question%s", n, plural(n)))
		}
		switch it.State {
		case ReadinessNeedsAnswers:
			rep.NeedsAnswers = append(rep.NeedsAnswers, it)
		case ReadinessBlocked:
			rep.Blocked = append(rep.Blocked, it)
		default:
			rep.Ready = append(rep.Ready, it)
		}
		rep.Total++
	}
	rep.DuplicateForms, err = s.duplicateFormGroups(ctx, unsent)
	rep.Counts = ReadinessCounts{Ready: len(rep.Ready), NeedsAnswers: len(rep.NeedsAnswers), Blocked: len(rep.Blocked), DuplicateForms: len(rep.DuplicateForms)}
	return rep, err
}

// duplicateFormGroups lists every form shared by two or more jobs when at least
// one of them is still to be sent. The sent ones stay in the group: they are
// the reason not to apply again. Dismissed leads leave it, or dismissing the
// others would never settle anything.
func (s *Store) duplicateFormGroups(ctx context.Context, unsent map[int64]bool) ([]DuplicateFormGroup, error) {
	groups := map[string]*DuplicateFormGroup{}
	err := eachRow(ctx, s.conn(), `SELECT j.id, j.company, j.title, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research'), j.url, COALESCE(f.form_url,'')
		FROM jobs j LEFT JOIN applications a ON a.job_id=j.id LEFT JOIN form_progress f ON f.job_id=j.id
		WHERE NOT `+notPursued+` ORDER BY j.id`, func(rows *sql.Rows) error {
		var j LinkedJob
		var posting, form string
		if err := rows.Scan(&j.JobID, &j.Company, &j.Title, &j.Status, &posting, &form); err != nil {
			return err
		}
		seen := ""
		for _, raw := range []string{posting, form} {
			id := formIdentity(raw)
			if id == "" || id == seen {
				continue
			}
			seen = id
			if groups[id] == nil {
				groups[id] = &DuplicateFormGroup{FormURL: strings.TrimSpace(raw)}
			}
			groups[id].Jobs = append(groups[id].Jobs, j)
		}
		return nil
	})
	out := []DuplicateFormGroup{}
	for _, g := range groups {
		if len(g.Jobs) > 1 && slices.ContainsFunc(g.Jobs, func(j LinkedJob) bool { return unsent[j.JobID] }) {
			out = append(out, *g)
		}
	}
	slices.SortFunc(out, func(a, b DuplicateFormGroup) int {
		return cmp.Or(cmp.Compare(a.Jobs[0].JobID, b.Jobs[0].JobID), cmp.Compare(a.FormURL, b.FormURL))
	})
	return out, err
}

func jobNumbers(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(parts, ", ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ScreeningQuestionBankItem is a reusable question and the jobs that ask it.
type ScreeningQuestionBankItem struct {
	ID         int64       `json:"id"`
	Scope      string      `json:"scope"` // "" for any employer, or one employer's name in lower case
	Prompt     string      `json:"prompt"`
	Answer     string      `json:"answer"`
	JobCount   int         `json:"jobCount"`
	LinkedJobs []LinkedJob `json:"linkedJobs"`
}

// ListScreeningQuestions returns the question bank: unanswered questions first,
// then those that the most jobs ask.
func (s *Store) ListScreeningQuestions(ctx context.Context) ([]ScreeningQuestionBankItem, error) {
	out := []ScreeningQuestionBankItem{}
	at := map[int64]int{}
	if err := eachRow(ctx, s.conn(), `SELECT id, scope, prompt, answer FROM screening_questions ORDER BY id`, func(rows *sql.Rows) error {
		q := ScreeningQuestionBankItem{LinkedJobs: []LinkedJob{}}
		if err := rows.Scan(&q.ID, &q.Scope, &q.Prompt, &q.Answer); err != nil {
			return err
		}
		at[q.ID] = len(out)
		out = append(out, q)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := eachRow(ctx, s.conn(), `SELECT l.question_id, j.id, j.company, j.title, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research')
		FROM job_questions l JOIN jobs j ON j.id=l.job_id LEFT JOIN applications a ON a.job_id=j.id
		ORDER BY j.company COLLATE NOCASE, j.title COLLATE NOCASE, j.id`, func(rows *sql.Rows) error {
		var qid int64
		var j LinkedJob
		if err := rows.Scan(&qid, &j.JobID, &j.Company, &j.Title, &j.Status); err != nil {
			return err
		}
		if i, ok := at[qid]; ok {
			out[i].LinkedJobs = append(out[i].LinkedJobs, j)
			out[i].JobCount++
		}
		return nil
	}); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b ScreeningQuestionBankItem) int {
		aOpen, bOpen := strings.TrimSpace(a.Answer) == "", strings.TrimSpace(b.Answer) == ""
		if aOpen != bOpen {
			if aOpen {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.JobCount, a.JobCount), cmp.Compare(strings.ToLower(a.Prompt), strings.ToLower(b.Prompt)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

const maxScreeningAnswer = 16000

// SaveScreeningAnswerByID saves the reusable answer to one question. An empty
// answer puts the question back among the unanswered ones.
func (s *Store) SaveScreeningAnswerByID(ctx context.Context, questionID int64, answer string) error {
	if questionID < 1 {
		return InputError("Choose a saved question.")
	}
	if utf8.RuneCountInString(answer) > maxScreeningAnswer {
		return InputError("The answer must be 16,000 characters or fewer.")
	}
	return s.SaveScreeningAnswer(ctx, questionID, answer)
}

// SaveScreeningAnswerByPrompt saves the reusable answer to a question given in
// its own words, and adds the question if it is new. Scope is "" or "general"
// for any employer, or the employer's name.
func (s *Store) SaveScreeningAnswerByPrompt(ctx context.Context, prompt, scope, answer string) (int64, error) {
	if err := cleanFields(textIn{"The question", &prompt, maxProse}, textIn{"The employer", &scope, maxLine}); err != nil {
		return 0, err
	}
	answer = cleanText(answer)
	prompt = strings.TrimSpace(prompt)
	key := strings.ToLower(strings.Join(strings.Fields(prompt), " "))
	scope = strings.ToLower(strings.TrimSpace(scope))
	switch {
	case key == "":
		return 0, InputError("Enter the question.")
	case scope == "employer":
		return 0, InputError("Give the employer's name as the scope, or use general.")
	case scope == "general":
		scope = ""
	}
	if utf8.RuneCountInString(answer) > maxScreeningAnswer {
		return 0, InputError("The answer must be 16,000 characters or fewer.")
	}
	var id int64
	err := s.conn().QueryRowContext(ctx, `INSERT INTO screening_questions(prompt, normalized, scope, answer) VALUES(?,?,?,?)
		ON CONFLICT(normalized, scope) DO UPDATE SET answer=excluded.answer RETURNING id`, prompt, key, scope, strings.TrimSpace(answer)).Scan(&id)
	return id, err
}

// EmployerMessageRow is one imported employer email. The tracker keeps when it
// came and what it was about, not its text.
type EmployerMessageRow struct {
	MessageKey string `json:"messageKey"`
	JobID      int64  `json:"jobId"`
	Company    string `json:"company"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Received   string `json:"received"`
	Kind       string `json:"kind"`     // Receipt, Recruiter reply, Interview or Rejection
	FollowUp   string `json:"followUp"` // when the employer said a reply would come
}

var employerMessageKinds = []string{"Receipt", "Recruiter reply", "Interview", "Rejection"}

// ListEmployerMessages returns the newest messages of one kind, or of every
// kind when kind is "" or "all". The limit is 100 unless given, and 500 at most.
func (s *Store) ListEmployerMessages(ctx context.Context, kind string, limit int) ([]EmployerMessageRow, error) {
	kind = strings.TrimSpace(kind)
	if strings.EqualFold(kind, "all") {
		kind = ""
	}
	if kind != "" {
		i := slices.IndexFunc(employerMessageKinds, func(k string) bool { return strings.EqualFold(k, kind) })
		if i < 0 {
			return nil, InputError("Choose Receipt, Recruiter reply, Interview, or Rejection.")
		}
		kind = employerMessageKinds[i]
	}
	if limit <= 0 {
		limit = 100
	}
	out := []EmployerMessageRow{}
	err := eachRow(ctx, s.conn(), `SELECT m.message_key, j.id, j.company, j.title, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research'), m.received, m.kind, m.follow_up
		FROM employer_messages m JOIN jobs j ON j.id=m.job_id LEFT JOIN applications a ON a.job_id=j.id
		WHERE ?='' OR m.kind=? ORDER BY m.received DESC, j.company COLLATE NOCASE, j.title COLLATE NOCASE, m.message_key LIMIT ?`, func(rows *sql.Rows) error {
		var m EmployerMessageRow
		if err := rows.Scan(&m.MessageKey, &m.JobID, &m.Company, &m.Title, &m.Status, &m.Received, &m.Kind, &m.FollowUp); err != nil {
			return err
		}
		out = append(out, m)
		return nil
	}, kind, kind, min(limit, 500))
	return out, err
}

// ApplicationLogRow is one submitted application and its log, if it has one.
type ApplicationLogRow struct {
	JobID          int64  `json:"jobId"`
	Company        string `json:"company"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	AppliedDate    string `json:"appliedDate"`
	Missing        bool   `json:"missing"` // no log yet
	CompanySummary string `json:"companySummary"`
	JobSummary     string `json:"jobSummary"`
	FitNotes       string `json:"fitNotes"`
	Notes          string `json:"notes"`
	Sources        string `json:"sources"`
	UpdatedAt      string `json:"updatedAt"`
}

// ListApplicationLogs returns every submitted application that has each word of
// the query in its names or log. Sort is "applied" (the default: newest
// application first), "missing" (those without a log first), "recent" (the last
// edited log first) or "company".
func (s *Store) ListApplicationLogs(ctx context.Context, query, sort string) ([]ApplicationLogRow, error) {
	out := []ApplicationLogRow{}
	words := strings.Fields(strings.ToLower(query))
	err := eachRow(ctx, s.conn(), `SELECT job_id, company, title, status, applied, missing, company_summary, job_summary, fit_notes, notes, sources, updated_at FROM (
		SELECT j.id job_id, j.company, j.title, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research') status,
			COALESCE(NULLIF(trim(a.applied_date),''), trim(j.applied_date), '') applied, l.job_id IS NULL missing,
			COALESCE(l.company_summary,'') company_summary, COALESCE(l.job_summary,'') job_summary, COALESCE(l.fit_notes,'') fit_notes,
			COALESCE(l.notes,'') notes, COALESCE(l.sources,'') sources, COALESCE(l.updated_at,'') updated_at
		FROM jobs j LEFT JOIN applications a ON a.job_id=j.id LEFT JOIN application_logs l ON l.job_id=j.id)
		WHERE applied<>'' OR status IN ('Applied','Screening','Interviewing','Offer','Accepted')
		ORDER BY applied DESC, job_id DESC`, func(rows *sql.Rows) error {
		var r ApplicationLogRow
		if err := rows.Scan(&r.JobID, &r.Company, &r.Title, &r.Status, &r.AppliedDate, &r.Missing, &r.CompanySummary, &r.JobSummary, &r.FitNotes, &r.Notes, &r.Sources, &r.UpdatedAt); err != nil {
			return err
		}
		hay := strings.ToLower(strings.Join([]string{r.Company, r.Title, r.CompanySummary, r.JobSummary, r.FitNotes, r.Notes, r.Sources}, " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			out = append(out, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	switch strings.TrimSpace(sort) {
	case "missing":
		slices.SortStableFunc(out, func(a, b ApplicationLogRow) int {
			if a.Missing == b.Missing {
				return 0
			}
			if a.Missing {
				return -1
			}
			return 1
		})
	case "recent":
		slices.SortStableFunc(out, func(a, b ApplicationLogRow) int { return cmp.Compare(b.UpdatedAt, a.UpdatedAt) })
	case "company":
		slices.SortStableFunc(out, func(a, b ApplicationLogRow) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a.Company), strings.ToLower(b.Company)), cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
		})
	case "", "applied":
	default:
		return nil, InputError("Sort by applied, missing, recent, or company.")
	}
	return out, nil
}

// SubmittedFileData is a file exactly as it was sent to an employer.
type SubmittedFileData struct {
	SubmissionID int64  `json:"submissionId"`
	JobID        int64  `json:"jobId"`
	Kind         string `json:"kind"` // resume or letter
	Filename     string `json:"filename"`
	ContentType  string `json:"contentType"`
	Content      []byte `json:"content"`
}

// GetSubmittedFile returns the résumé or cover letter sent with a submission.
// The filename is safe to use in a download header.
func (s *Store) GetSubmittedFile(ctx context.Context, submissionID int64, kind string) (SubmittedFileData, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "resume", "résumé":
		kind = "resume"
	case "letter", "cover letter", "cover_letter":
		kind = "letter"
	default:
		return SubmittedFileData{}, InputError("Choose the résumé or the cover letter.")
	}
	f := SubmittedFileData{SubmissionID: submissionID, Kind: kind}
	err := s.conn().QueryRowContext(ctx, `SELECT h.job_id, f.filename, f.content FROM submitted_files f JOIN submission_history h ON h.id=f.submission_id
		WHERE f.submission_id=? AND f.kind=?`, submissionID, kind).Scan(&f.JobID, &f.Filename, &f.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return SubmittedFileData{}, ErrNotFound
	}
	if err != nil {
		return SubmittedFileData{}, err
	}
	fallback := "resume"
	if kind == "letter" {
		fallback = "cover-letter"
	}
	f.Filename = safeFilename(f.Filename, fallback)
	f.ContentType = documentContentType(f.Filename)
	return f, nil
}

// documentContentType knows only document types. Anything else is a plain
// download, so a stored file can never be served as a page.
func documentContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "application/pdf"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".doc":
		return "application/msword"
	case ".rtf":
		return "application/rtf"
	case ".txt", ".md":
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

// safeFilename keeps the last part of a stored name without the characters that
// break a header or a file system, or that make one name look like another.
func safeFilename(raw, fallback string) string {
	name := strings.ToValidUTF8(raw, "")
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), strings.ContainsRune(`<>:"|?*;%`, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	name = strings.TrimRight(strings.TrimLeft(name, ". "), ". ")
	ext := path.Ext(name)
	stem := strings.TrimRight(strings.TrimSuffix(name, ext), ". ")
	if len(ext) > 10 {
		stem, ext = name, ""
	}
	if stem == "" {
		stem = fallback
	}
	switch base := strings.ToUpper(stem); {
	case base == "CON", base == "PRN", base == "AUX", base == "NUL",
		len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9':
		stem = "_" + stem // Windows keeps these names for devices
	}
	if r := []rune(stem); len(r) > 100 {
		stem = strings.TrimSpace(string(r[:100]))
	}
	return stem + ext
}

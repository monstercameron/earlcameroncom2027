//go:build !js || !wasm

package jobs

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The kinds of work Today lists.
const (
	TodayInvite    = "invite"    // an interview to arrange
	TodayInterview = "interview" // an interview to attend, or to record the outcome of
	TodayDeadline  = "deadline"  // an application window that is closing or has closed
	TodayFollow    = "follow"    // a follow-up, or an employer's promised reply, that is due
)

// todayWindowDays is how far ahead Today looks.
const todayWindowDays = 7

// TodayItem is one thing to do. ActionKey holds the record and the date it was
// for, so a new date is a new item, even when the old one was done.
type TodayItem struct {
	ActionKey    string `json:"actionKey"`
	Kind         string `json:"kind"`     // invite, interview, deadline or follow
	Priority     int    `json:"priority"` // 0 comes first
	JobID        int64  `json:"jobId"`
	Company      string `json:"company"`
	Title        string `json:"title"`
	Status       string `json:"status"` // the application's status
	Summary      string `json:"summary"`
	Detail       string `json:"detail,omitempty"`
	DueDate      string `json:"dueDate"` // YYYY-MM-DD, or YYYY-MM-DDTHH:MM for an interview
	Done         bool   `json:"done"`
	SnoozedUntil string `json:"snoozedUntil,omitempty"` // set only while the snooze still runs
	URL          string `json:"url,omitempty"`          // the posting, as it was saved
}

// todayDetailMost is how long a detail can be. A contact can hold a whole
// signature or a page of notes; the job itself has all of it.
const todayDetailMost = 240

// oneLine is text on one line, cut to most letters.
func oneLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
}

type rowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// ListTodayActions returns the open items, most pressing first. includeDone
// adds the done and snoozed ones, which is what a page needs to offer "reopen".
func (s *Store) ListTodayActions(ctx context.Context, includeDone bool) ([]TodayItem, error) {
	all, err := s.todayItems(ctx, s.conn())
	if err != nil {
		return nil, err
	}
	out := []TodayItem{}
	for _, it := range all {
		if includeDone || (!it.Done && it.SnoozedUntil == "") {
			out = append(out, it)
		}
	}
	return out, nil
}

// TodayQuery asks for a part of the list. A Limit of 0 means all of it.
type TodayQuery struct {
	Kind          string // "" for every kind
	IncludeDone   bool   // also the done and the snoozed
	Limit, Offset int
}

// TodayPage is a part of the list, and how much there is of everything.
type TodayPage struct {
	Items               []TodayItem
	Total               int // what the query matches, however few of them Items has
	Open, Done, Snoozed int // of every kind
	OpenOf              map[string]int
}

// todayKinds is the order of the page's sections.
var todayKinds = []string{TodayInvite, TodayInterview, TodayDeadline, TodayFollow}

// ListTodayPage returns the items kind by kind, in each the open ones first and
// the most pressing first, so that a page reads on where the last one stopped.
func (s *Store) ListTodayPage(ctx context.Context, q TodayQuery) (TodayPage, error) {
	all, err := s.todayItems(ctx, s.conn())
	if err != nil {
		return TodayPage{}, err
	}
	out := TodayPage{Items: []TodayItem{}, OpenOf: map[string]int{}}
	settled := func(it TodayItem) int {
		if it.Done || it.SnoozedUntil != "" {
			return 1
		}
		return 0
	}
	var list []TodayItem
	for _, it := range all {
		switch {
		case it.SnoozedUntil != "":
			out.Snoozed++
		case it.Done:
			out.Done++
		default:
			out.Open++
			out.OpenOf[it.Kind]++
		}
		if (q.Kind == "" || q.Kind == it.Kind) && (q.IncludeDone || settled(it) == 0) {
			list = append(list, it)
		}
	}
	slices.SortStableFunc(list, func(a, b TodayItem) int {
		return cmp.Or(cmp.Compare(slices.Index(todayKinds, a.Kind), slices.Index(todayKinds, b.Kind)), cmp.Compare(settled(a), settled(b)))
	})
	out.Total = len(list)
	list = list[min(max(q.Offset, 0), len(list)):]
	if q.Limit > 0 {
		list = list[:min(q.Limit, len(list))]
	}
	out.Items = append(out.Items, list...)
	return out, nil
}

type todayJob struct {
	id, appID                       int64
	company, title, status, contact string
	url                             string
	applied, deadline, due          string
	dismissed                       bool
	statusChanged                   string // when the status last changed
	inviteMail                      string // when the last interview email came in
	replyDates                      map[string]bool
	interviews                      []Interview
	lastScheduled                   string
}

func (s *Store) loadTodayJobs(ctx context.Context, q rowQuerier) ([]*todayJob, error) {
	var list []*todayJob
	byID, byApp := map[int64]*todayJob{}, map[int64]*todayJob{}
	err := eachRow(ctx, q, `SELECT j.id, COALESCE(a.id,0), j.company, j.title,
		COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research'),
		COALESCE(NULLIF(trim(a.contact),''), trim(j.contact), ''),
		COALESCE(NULLIF(trim(a.applied_date),''), trim(j.applied_date), ''),
		trim(COALESCE(j.application_deadline,'')),
		COALESCE(NULLIF(trim(a.follow_up_date),''), trim(j.follow_up_date), ''),
		EXISTS(SELECT 1 FROM job_dismissals d WHERE d.job_id=j.id), trim(COALESCE(j.url,''))
		FROM jobs j LEFT JOIN applications a ON a.job_id=j.id`, func(rows *sql.Rows) error {
		j := &todayJob{replyDates: map[string]bool{}}
		if err := rows.Scan(&j.id, &j.appID, &j.company, &j.title, &j.status, &j.contact, &j.applied, &j.deadline, &j.due, &j.dismissed, &j.url); err != nil {
			return err
		}
		if statusStageKind[j.status] == "closed" {
			return nil
		}
		list = append(list, j)
		byID[j.id] = j
		if j.appID > 0 {
			byApp[j.appID] = j
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = eachRow(ctx, q, `SELECT application_id, max(occurred_at) FROM application_events WHERE kind='Status changed' GROUP BY application_id`, func(rows *sql.Rows) error {
		var id int64
		var at string
		if err := rows.Scan(&id, &at); err != nil {
			return err
		}
		if j := byApp[id]; j != nil {
			j.statusChanged = at
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = eachRow(ctx, q, `SELECT job_id, received, kind, follow_up FROM employer_messages`, func(rows *sql.Rows) error {
		var id int64
		var received, kind, reply string
		if err := rows.Scan(&id, &received, &kind, &reply); err != nil {
			return err
		}
		if j := byID[id]; j != nil {
			if kind == "Interview" {
				j.inviteMail = max(j.inviteMail, received)
			}
			if reply != "" {
				j.replyDates[reply] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = eachRow(ctx, q, `SELECT id, application_id, trim(COALESCE(scheduled_at,'')), COALESCE(kind,''), COALESCE(interviewer,''), COALESCE(outcome,'') FROM interviews ORDER BY id`, func(rows *sql.Rows) error {
		var iv Interview
		if err := rows.Scan(&iv.ID, &iv.ApplicationID, &iv.ScheduledAt, &iv.Kind, &iv.Interviewer, &iv.Outcome); err != nil {
			return err
		}
		if j := byApp[iv.ApplicationID]; j != nil {
			j.interviews = append(j.interviews, iv)
			if day := isoDay(iv.ScheduledAt); day > j.lastScheduled {
				j.lastScheduled = day
			}
		}
		return nil
	})
	return list, err
}

func (s *Store) todayItems(ctx context.Context, q rowQuerier) ([]TodayItem, error) {
	today := s.todayISO()
	week := s.now().AddDate(0, 0, todayWindowDays).Format(time.DateOnly)
	list, err := s.loadTodayJobs(ctx, q)
	if err != nil {
		return nil, err
	}
	saved := map[string]string{} // action key → snoozed until; "" means done
	if err := eachRow(ctx, q, `SELECT task_key, snoozed_until FROM today_actions`, func(rows *sql.Rows) error {
		var key, until string
		if err := rows.Scan(&key, &until); err != nil {
			return err
		}
		saved[key] = until
		return nil
	}); err != nil {
		return nil, err
	}

	out := []TodayItem{}
	add := func(j *todayJob, it TodayItem) {
		it.JobID, it.Company, it.Title, it.Status, it.URL = j.id, j.company, j.title, j.status, j.url
		it.Detail = oneLine(it.Detail, todayDetailMost)
		out = append(out, it)
	}
	// state applies what was saved for the item's key.
	state := func(it TodayItem) TodayItem {
		if until, ok := saved[it.ActionKey]; ok {
			it.Done = until == ""
			if until > today {
				it.SnoozedUntil = until
			}
		}
		return it
	}
	byID := map[int64]*todayJob{}
	for _, j := range list {
		byID[j.id] = j

		if j.status == "Interviewing" && (j.lastScheduled == "" || isoDay(j.inviteMail) > j.lastScheduled) {
			it := TodayItem{ActionKey: fmt.Sprintf("invite:%d:%s", j.id, max(j.statusChanged, j.inviteMail)), Kind: TodayInvite, Summary: "Arrange interview", DueDate: today}
			if day := isoDay(j.inviteMail); day != "" {
				it.Detail = "Interview message received " + day
			} else {
				it.Detail = "No interview is scheduled yet"
			}
			add(j, state(it))
		}

		for _, iv := range j.interviews {
			day := isoDay(iv.ScheduledAt)
			if day == "" || day > week || strings.TrimSpace(iv.Outcome) != "" {
				continue
			}
			it := TodayItem{ActionKey: fmt.Sprintf("interview:%d:%s", iv.ID, iv.ScheduledAt), Kind: TodayInterview, Priority: 1, Summary: "Scheduled interview", DueDate: iv.ScheduledAt}
			if day < today {
				it.Summary = "Interview follow-up"
			}
			it.Detail = strings.TrimSpace(iv.Kind)
			if who := strings.TrimSpace(iv.Interviewer); who != "" {
				it.Detail = strings.TrimSpace(it.Detail + " with " + who)
			}
			if day < today {
				it.Detail = strings.TrimPrefix(it.Detail+" · Record the outcome", " · ")
			}
			add(j, state(it))
		}

		unapplied := j.applied == "" && (j.status == "Research" || j.status == "Interested" || j.status == "Preparing")
		if unapplied && !j.dismissed && j.deadline != "" && validDate(j.deadline) && j.deadline <= week {
			it := TodayItem{ActionKey: fmt.Sprintf("deadline:%d:%s", j.id, j.deadline), Kind: TodayDeadline, Priority: 2, Summary: "Application closes", Detail: "Not applied yet", DueDate: j.deadline}
			if j.deadline < today {
				it.Summary = "Application deadline passed"
			}
			add(j, state(it))
		}

		if j.due != "" && validDate(j.due) {
			it := followItem(j, j.due)
			// An employer's reply date shows a week ahead; Earl's own only when it comes.
			if j.due <= today || (j.replyDates[j.due] && j.due <= week) {
				// Done clears the date, so one that is back was set again.
				if it = state(it); it.Done {
					it.Done = false
				}
				add(j, it)
			}
		}
	}

	// A follow-up that was done or put off no longer has its own date on the
	// job, so it comes from the saved key.
	for key, until := range saved {
		id, day, ok := parseFollowKey(key)
		j := byID[id]
		if !ok || j == nil || j.due == day {
			continue
		}
		it := followItem(j, day)
		switch {
		case until == "" && j.due == "":
			it.Done = true
		case until > today && j.due == until:
			it.SnoozedUntil = until
		default:
			continue
		}
		add(j, it)
	}

	slices.SortStableFunc(out, func(a, b TodayItem) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.DueDate, b.DueDate),
			cmp.Compare(strings.ToLower(a.Company), strings.ToLower(b.Company)), cmp.Compare(a.Title, b.Title),
			cmp.Compare(a.JobID, b.JobID), cmp.Compare(a.ActionKey, b.ActionKey))
	})
	return out, nil
}

func followItem(j *todayJob, day string) TodayItem {
	it := TodayItem{ActionKey: fmt.Sprintf("follow:%d:%s", j.id, day), Kind: TodayFollow, Priority: 3, Summary: "Follow up", DueDate: day}
	if j.replyDates[day] {
		it.Priority, it.Summary = 2, "Employer response due"
	}
	if j.contact != "" {
		it.Detail = "Contact: " + j.contact
	}
	return it
}

func parseFollowKey(key string) (jobID int64, day string, ok bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 || parts[0] != TodayFollow || parts[2] == "" || !validDate(parts[2]) {
		return 0, "", false
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	return id, parts[2], err == nil
}

// UpdateTodayAction marks one item "done", puts it off with "snooze" until a
// future date, or undoes either with "reopen". A done follow-up clears the date
// on the job, and a snoozed one moves it, so the board agrees with Today.
func (s *Store) UpdateTodayAction(ctx context.Context, key, action, snoozeUntil string) error {
	until := strings.TrimSpace(snoozeUntil)
	switch action {
	case "done", "reopen":
		until = ""
	case "snooze":
		if until == "" || !validDate(until) || until <= s.todayISO() {
			return InputError("Choose a future snooze date (YYYY-MM-DD).")
		}
	default:
		return InputError("Choose done, snooze, or reopen.")
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	items, err := s.todayItems(ctx, tx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(items, func(it TodayItem) bool { return it.ActionKey == key })
	if i < 0 {
		return ErrNotFound
	}
	it := items[i]
	if it.Kind == TodayFollow {
		due := "" // done
		switch {
		case action == "reopen", action == "snooze" && it.Summary == "Employer response due":
			// The employer's date stays; only the reminder waits.
			_, due, _ = parseFollowKey(key)
		case action == "snooze":
			due = until
		}
		if _, err := tx.ExecContext(ctx, `UPDATE applications SET follow_up_date=?, updated_at=CURRENT_TIMESTAMP WHERE job_id=?`, nullIfEmpty(due), it.JobID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET follow_up_date=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, nullIfEmpty(due), it.JobID); err != nil {
			return err
		}
	}
	if action == "reopen" {
		_, err = tx.ExecContext(ctx, `DELETE FROM today_actions WHERE task_key=?`, key)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO today_actions(task_key, snoozed_until) VALUES(?,?)
			ON CONFLICT(task_key) DO UPDATE SET snoozed_until=excluded.snoozed_until`, key, until)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// isoDay returns the date of a stored timestamp, or "" when it has none.
func isoDay(s string) string {
	if len(s) < 10 {
		return ""
	}
	if day := s[:10]; validDate(day) {
		return day
	}
	return ""
}

func eachRow(ctx context.Context, q rowQuerier, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

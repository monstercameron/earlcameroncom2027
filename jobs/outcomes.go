//go:build !js || !wasm

package jobs

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
)

// OutcomeGroup counts what became of the applications that have one thing in
// common: where the lead came from, the type of role, or the fit score.
type OutcomeGroup struct {
	Dimension     string  `json:"dimension"` // Lead source, Role type or Fit score
	Label         string  `json:"label"`
	Sent          int     `json:"sent"`
	Replies       int     `json:"replies"`    // a recruiter replied or invited
	Interviews    int     `json:"interviews"` // reached an interview or later
	ReplyRate     float64 `json:"replyRate"`  // 0..100
	InterviewRate float64 `json:"interviewRate"`
}

// outcomeApp is what the funnel already worked out about one application.
type outcomeApp struct {
	applied     bool
	interviewed bool
}

func (s *Store) outcomeGroups(ctx context.Context, apps map[int64]outcomeApp) ([]OutcomeGroup, error) {
	groups := map[[2]string]*OutcomeGroup{}
	err := eachRow(ctx, s.conn(), `SELECT j.id, COALESCE(NULLIF(trim(j.source),''),'Unknown'), COALESCE(NULLIF(trim(j.category),''),'Unknown'),
		CASE WHEN j.score_total IS NULL OR trim(j.score_total)='' THEN 'Unscored' WHEN j.score_total>=80 THEN '80 and above' WHEN j.score_total>=60 THEN '60–79' ELSE 'Below 60' END,
		EXISTS(SELECT 1 FROM employer_messages m WHERE m.job_id=j.id AND m.kind IN ('Recruiter reply','Interview')),
		EXISTS(SELECT 1 FROM employer_messages m WHERE m.job_id=j.id) OR EXISTS(SELECT 1 FROM submission_history h WHERE h.job_id=j.id)
		FROM jobs j JOIN applications a ON a.job_id=j.id ORDER BY j.id`, func(rows *sql.Rows) error {
		var id int64
		var source, category, band string
		var reply, evidence bool
		if err := rows.Scan(&id, &source, &category, &band, &reply, &evidence); err != nil {
			return err
		}
		app := apps[id]
		// Employer mail or a saved submission shows it was sent, even when nobody wrote the date down.
		if !app.applied && !evidence {
			return nil
		}
		for _, v := range [][2]string{{"Lead source", leadSource(source)}, {"Role type", category}, {"Fit score", band}} {
			key := [2]string{v[0], strings.ToLower(v[1])}
			g := groups[key]
			if g == nil {
				g = &OutcomeGroup{Dimension: v[0], Label: v[1]}
				groups[key] = g
			}
			g.Sent++
			if reply {
				g.Replies++
			}
			if app.interviewed {
				g.Interviews++
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := []OutcomeGroup{}
	for _, g := range groups {
		g.ReplyRate = 100 * float64(g.Replies) / float64(g.Sent)
		g.InterviewRate = 100 * float64(g.Interviews) / float64(g.Sent)
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b OutcomeGroup) int {
		return cmp.Or(cmp.Compare(a.Dimension, b.Dimension), cmp.Compare(b.Sent, a.Sent), cmp.Compare(a.Label, b.Label))
	})
	return out, nil
}

// leadBoards are the places leads come from, by what a source that names one has
// in it. The addresses of the boards contain the same words.
var leadBoards = []struct{ word, label string }{
	{"greenhouse", "Greenhouse"}, {"ashby", "Ashby"}, {"lever", "Lever"}, {"workday", "Workday"}, {"rippling", "Rippling"}, {"breezy", "Breezy"},
	{"smartrecruiters", "SmartRecruiters"}, {"workable", "Workable"}, {"icims", "iCIMS"}, {"jobvite", "Jobvite"},
	{"indeed", "Indeed"}, {"linkedin", "LinkedIn"}, {"glassdoor", "Glassdoor"}, {"ziprecruiter", "ZipRecruiter"}, {"dice.com", "Dice"},
	{"wellfound", "Wellfound"}, {"builtin.com", "Built In"}, {"built in", "Built In"}, {"remoteok", "RemoteOK"}, {"remote ok", "RemoteOK"},
	{"weworkremotely", "We Work Remotely"}, {"we work remotely", "We Work Remotely"}, {"ycombinator", "Y Combinator"}, {"y combinator", "Y Combinator"},
	{"hacker news", "Hacker News"}, {"referral", "Referral"}, {"referred by", "Referral"},
}

// leadSource names the place a lead was found. The source is free text, often an
// address or a note on how a date was checked, so nearly every one is different,
// and grouped as they are they compare nothing. The place named first counts.
func leadSource(source string) string {
	source = strings.TrimSpace(source)
	if source == "" {
		return "Unknown"
	}
	low, at, label := strings.ToLower(source), len(source), ""
	for _, b := range leadBoards {
		if i := wordStart(low, b.word); i >= 0 && i < at {
			at, label = i, b.label
		}
	}
	switch {
	case label != "":
		return label
	case strings.Contains(low, "career") || strings.Contains(low, "employer") || strings.Contains(low, "company site") || strings.Contains(low, "://"):
		return "Employer's own site"
	case len(source) <= 40:
		return source // a label of its own, such as "Meetup"
	}
	return "Other"
}

// wordStart is where word begins in s, not inside another word: "clever" is not
// the board Lever. It is -1 when s does not have it.
func wordStart(s, word string) int {
	for from := 0; ; {
		i := strings.Index(s[from:], word)
		if i < 0 {
			return -1
		}
		i += from
		if i == 0 || !(s[i-1] >= 'a' && s[i-1] <= 'z') {
			return i
		}
		from = i + 1
	}
}

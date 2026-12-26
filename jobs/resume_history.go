//go:build !js || !wasm

package jobs

import (
	"cmp"
	"context"
	"html"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

func educationReferences(lines []ResumeLine) []ResumeEducationEntry {
	refs := []ResumeEducationEntry{}
	for i := 0; i < len(lines); i++ {
		if lines[i].Kind != "educationSchool" {
			continue
		}
		entry, end := educationRecordAt(lines, i)
		ref := ResumeEducationEntry{Number: len(refs) + 1, School: entry.school, Credential: entry.program, Dates: entry.dates}
		if courseworkTitle.MatchString(entry.program) {
			ref.Coursework, ref.Credential = entry.program, ""
		}
		refs = append(refs, ref)
		i = end
	}
	return refs
}

func educationDateComparison(text string) (calendar, qualifier string) {
	value, expected := educationDateValue(text)
	if expected {
		qualifier = "expected"
	} else {
		word, _, _ := strings.Cut(strings.ToLower(text), " ")
		if word == "graduated" || word == "completed" {
			qualifier = word
		}
	}
	return employmentDateKey(value), qualifier
}

func employmentFieldStatus(observed, expected, other string) string {
	got, want := cleanField(observed), cleanField(expected)
	switch {
	case strings.EqualFold(got, want):
		return FieldMatch
	case got == "":
		return FieldEmpty
	case other != "" && strings.EqualFold(got, cleanField(other)):
		return FieldOther
	case want == "":
		return FieldNotListed
	case strings.EqualFold(got, withoutTeam(want)):
		return FieldPartial
	case html.UnescapeString(got) == want:
		return FieldEscaped
	case damagedField(want, got):
		return FieldEncoding
	}
	return FieldDifferent
}

// ResumeEducationEntry is one school on the résumé.
type ResumeEducationEntry struct {
	Number     int    `json:"entry"`
	School     string `json:"school"`
	Credential string `json:"credential,omitempty"`
	Coursework string `json:"coursework,omitempty"` // study without a degree claim
	Dates      string `json:"dates,omitempty"`
}

// ResumeEducationIn holds one education row of an application form. Leave a
// field nil when the form doesn't have it; an empty string means it is blank.
// With no fields at all the check only lists the entries.
type ResumeEducationIn struct {
	JobID      int64   `json:"jobId"`
	DocumentID int64   `json:"documentId,omitempty"` // a saved résumé; blank means the job's newest
	Entry      int     `json:"entry,omitempty"`      // from the list, starting at 1; blank picks the closest
	School     *string `json:"school,omitempty"`
	Credential *string `json:"credential,omitempty"`
	Dates      *string `json:"dates,omitempty"`
}

// ResumeEducationCheck is the result of checking one education row.
type ResumeEducationCheck struct {
	Entries  []ResumeEducationEntry `json:"entries"`
	Source   string                 `json:"source"` // resume or profile: where Entries came from
	Selected int                    `json:"selected,omitempty"`
	OK       bool                   `json:"ok"`
	Fields   []FormField            `json:"fields"`
	Warnings []string               `json:"warnings"`
	Resume   ResumeReference        `json:"resume"`
}

const historyFieldLimit = 4096

// CompareResumeEducation checks a form's school, credential and dates against
// the résumé, and flags study the profile keeps off it.
func (s *Store) CompareResumeEducation(ctx context.Context, in ResumeEducationIn) (ResumeEducationCheck, error) {
	ref, p, err := s.resumeReference(ctx, in.JobID, in.DocumentID)
	if err != nil {
		return ResumeEducationCheck{}, err
	}
	r, err := compareEducation(ref.text, p, in)
	r.Resume = ref
	return r, err
}

func compareEducation(text string, p Profile, in ResumeEducationIn) (ResumeEducationCheck, error) {
	r := ResumeEducationCheck{Source: "resume", OK: true, Fields: []FormField{}, Warnings: []string{}}
	r.Entries = educationReferences(parseResumeFields(text, p))
	var hidden []ResumeEducationEntry
	var allowed []ResumeEducationEntry
	for _, e := range p.Education {
		entry := ResumeEducationEntry{School: e.Org, Credential: e.Title, Dates: dateRange(e.Start, e.End)}
		if courseworkTitle.MatchString(e.Title) {
			entry.Coursework, entry.Credential = e.Title, ""
		}
		if e.OnResume {
			entry.Number = len(allowed) + 1
			allowed = append(allowed, entry)
		} else {
			hidden = append(hidden, entry)
		}
	}
	for _, e := range r.Entries {
		for _, h := range hidden {
			if sameStudy(e, h) && !slices.ContainsFunc(allowed, func(a ResumeEducationEntry) bool { return sameStudy(e, a) }) {
				r.Warnings = append(r.Warnings, "The résumé lists "+describeStudy(e)+", but the profile keeps that entry off résumés.")
				break
			}
		}
	}
	if len(r.Entries) == 0 && len(allowed) > 0 {
		r.Source, r.Entries = "profile", allowed
	}

	values := []struct {
		field string
		value *string
	}{{"school", in.School}, {"credential", in.Credential}, {"dates", in.Dates}}
	given, blank := false, true
	for _, v := range values {
		if v.value == nil {
			continue
		}
		given = true
		blank = blank && strings.TrimSpace(*v.value) == ""
		if len(*v.value) > historyFieldLimit {
			return ResumeEducationCheck{}, InputError("Each education field must be 4 KB or less.")
		}
	}
	if in.Entry < 0 || in.Entry > len(r.Entries) {
		return ResumeEducationCheck{}, InputError("Choose an education entry from the list.")
	}
	if !given {
		r.Selected = in.Entry
		return r, nil
	}
	check := func(entry ResumeEducationEntry) (fields []FormField, score int) {
		for _, v := range values {
			if v.value == nil {
				continue
			}
			f := educationField(entry, v.field, *v.value)
			fields = append(fields, f)
			if strings.TrimSpace(*v.value) != "" {
				score += fieldCloseness(f.Status)
			}
		}
		return fields, score
	}
	best, ties := 0, 0
	r.Selected = in.Entry
	if in.Entry == 0 {
		for _, e := range r.Entries {
			switch _, score := check(e); {
			case score > best:
				best, ties, r.Selected = score, 0, e.Number
			case score == best && score > 0:
				ties++
			}
		}
		if ties > 0 {
			r.Warnings = append(r.Warnings, "More than one education entry fits these values. Give the entry number to be sure.")
		}
		if r.Selected == 0 && len(r.Entries) == 1 {
			r.Selected = 1
		}
	}
	if r.Selected > 0 {
		r.Fields, _ = check(r.Entries[r.Selected-1])
	} else {
		for _, v := range values {
			if v.value == nil {
				continue
			}
			f := FormField{Field: v.field, Observed: strings.TrimSpace(*v.value)}
			switch {
			case f.Observed == "" && len(r.Entries) == 0:
				f.Status, f.Message = FieldMatch, "Blank, as it should be: the résumé lists no education."
			case f.Observed == "":
				f.Status, f.Message = FieldEmpty, "The form left this field blank."
			case len(r.Entries) == 0:
				f.Status, f.Message = FieldUnexpected, "The résumé lists no education, so clear this field."
			default:
				f.Status, f.Message = FieldDifferent, "This fits no education entry on the résumé."
			}
			r.Fields = append(r.Fields, f)
		}
	}
	// A school parser can pull study from elsewhere, such as an older upload.
	// Name it as something the profile holds back rather than a spelling slip.
	for i := range r.Fields {
		f := &r.Fields[i]
		if f.Observed == "" || fieldCloseness(f.Status) > 0 || f.Status == FieldOther {
			continue
		}
		for _, h := range hidden {
			if educationField(h, f.Field, f.Observed).Status == FieldMatch && f.Field != "dates" {
				f.Status, f.Message = FieldUnexpected, "The profile keeps this education entry off résumés. Clear it from the form."
				break
			}
		}
	}
	for i := range r.Fields {
		r.Fields[i].Source = r.Source
		r.OK = r.OK && r.Fields[i].Status == FieldMatch
	}
	if blank && r.Selected > 0 {
		r.OK = false
	}
	return r, nil
}

func sameStudy(a, b ResumeEducationEntry) bool {
	program := func(e ResumeEducationEntry) string { return e.Credential + e.Coursework }
	return a.School != "" && equalResumeText(a.School, b.School) && (program(a) == "" || program(b) == "" || equalResumeText(program(a), program(b))) ||
		a.School == "" && program(a) != "" && equalResumeText(program(a), program(b))
}

func describeStudy(e ResumeEducationEntry) string {
	what := cmp.Or(e.Credential, e.Coursework)
	switch {
	case what == "":
		return e.School
	case e.School == "":
		return what
	}
	return what + " at " + e.School
}

// fieldCloseness ranks how well a value fits an entry when choosing one.
func fieldCloseness(status string) int {
	switch status {
	case FieldMatch:
		return 3
	case FieldPartial, FieldEncoding, FieldEscaped, FieldPrecision, FieldQualification:
		return 2
	case FieldOther:
		return 1
	}
	return 0
}

func educationField(ref ResumeEducationEntry, field, value string) FormField {
	f := FormField{Field: field, Observed: strings.TrimSpace(value)}
	other := ""
	switch field {
	case "school":
		f.Expected, other = ref.School, ref.Credential
	case "credential":
		f.Expected, other = ref.Credential, ref.School
	case "dates":
		f.Expected = ref.Dates
	}
	set := func(status, message string) FormField { f.Status, f.Message = status, message; return f }
	got, want := cleanField(value), cleanField(f.Expected)
	switch {
	case strings.EqualFold(got, want):
		return set(FieldMatch, "Matches this entry.")
	case want == "":
		if field == "credential" && ref.Coursework != "" {
			return set(FieldNotListed, "This entry lists coursework and no degree. Check the field before claiming a credential.")
		}
		return set(FieldNotListed, "This entry has no value for the field. Check what the form filled in.")
	case got == "":
		return set(FieldEmpty, "The form left this field blank.")
	case field == "dates" && educationDate(got) && educationDate(want):
		actual, aq := educationDateComparison(got)
		expected, eq := educationDateComparison(want)
		switch {
		case actual != expected:
			return set(FieldDifferent, "The dates or their precision differ. Check the full dates of study.")
		case aq != eq:
			return set(FieldQualification, "The dates agree. Check whether the form says graduation is expected or complete.")
		}
		return set(FieldMatch, "The dates mean the same.")
	case strings.EqualFold(got, cleanField(other)):
		return set(FieldOther, "This value belongs in the other education field.")
	case html.UnescapeString(got) == want:
		return set(FieldEscaped, "The form shows an escaped character. Use the résumé's spelling.")
	case damagedField(want, got):
		return set(FieldEncoding, "Text conversion changed the spelling. Use the résumé's spelling.")
	case strings.HasPrefix(want, got):
		return set(FieldPartial, "The form has only the beginning of this value.")
	}
	return set(FieldDifferent, "Differs from this entry.")
}

func cleanField(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), " ") }

func damagedField(want, got string) bool {
	return incorrectlyDecodedField(want, got) || strings.Contains(got, replacementChar) && !strings.Contains(want, replacementChar)
}

// ResumeEmploymentEntry is one job on the résumé.
type ResumeEmploymentEntry struct {
	Number   int    `json:"entry"`
	Title    string `json:"jobTitle"`
	Employer string `json:"employer"`
	Dates    string `json:"dates,omitempty"`
}

// ResumeEmploymentIn holds one work row of an application form, with the same
// rules for nil and empty fields as ResumeEducationIn.
type ResumeEmploymentIn struct {
	JobID      int64   `json:"jobId"`
	DocumentID int64   `json:"documentId,omitempty"` // a saved résumé; blank means the job's newest
	Entry      int     `json:"entry,omitempty"`      // from the list, starting at 1; blank picks the closest
	JobTitle   *string `json:"jobTitle,omitempty"`
	Employer   *string `json:"employer,omitempty"`
	Dates      *string `json:"dates,omitempty"`
}

// ResumeEmploymentCheck is the result of checking one work row.
type ResumeEmploymentCheck struct {
	Entries  []ResumeEmploymentEntry `json:"entries"`
	Source   string                  `json:"source"` // resume or profile: where Entries came from
	Selected int                     `json:"selected,omitempty"`
	OK       bool                    `json:"ok"`
	Fields   []FormField             `json:"fields"`
	Message  string                  `json:"message,omitempty"`
	Warnings []string                `json:"warnings"`
	Resume   ResumeReference         `json:"resume"`
}

// CompareResumeEmployment checks a form's job title, employer and dates against
// the résumé, and the résumé's own dates against the profile.
func (s *Store) CompareResumeEmployment(ctx context.Context, in ResumeEmploymentIn) (ResumeEmploymentCheck, error) {
	ref, p, err := s.resumeReference(ctx, in.JobID, in.DocumentID)
	if err != nil {
		return ResumeEmploymentCheck{}, err
	}
	r, err := compareEmployment(ref.text, p, in)
	r.Resume = ref
	return r, err
}

func compareEmployment(text string, p Profile, in ResumeEmploymentIn) (ResumeEmploymentCheck, error) {
	r := ResumeEmploymentCheck{Source: "resume", OK: true, Fields: []FormField{}, Warnings: []string{}}
	r.Entries = employmentReferences(parseResumeFields(text, p), p)
	if len(r.Entries) == 0 {
		r.Source = "profile"
		for _, e := range p.Experience {
			if e.OnResume {
				r.Entries = append(r.Entries, ResumeEmploymentEntry{Number: len(r.Entries) + 1, Title: e.Title, Employer: e.Org, Dates: dateRange(e.Start, e.End)})
			}
		}
	}
	if r.Entries == nil {
		r.Entries = []ResumeEmploymentEntry{}
	}
	if in.Entry < 0 || in.Entry > len(r.Entries) {
		return ResumeEmploymentCheck{}, InputError("Choose a job from the list.")
	}
	r.Selected = in.Entry
	if in.JobTitle == nil && in.Employer == nil && in.Dates == nil {
		return r, nil
	}
	for _, v := range []*string{in.JobTitle, in.Employer, in.Dates} {
		if v != nil && len(*v) > historyFieldLimit {
			return ResumeEmploymentCheck{}, InputError("Each work field must be 4 KB or less.")
		}
	}
	check := func(e ResumeEmploymentEntry) (fields []FormField, score int) {
		add := func(name string, value *string, status, expected string) {
			if value == nil {
				return
			}
			fields = append(fields, FormField{Field: name, Status: status, Expected: expected, Observed: strings.TrimSpace(*value), Source: r.Source, Message: employmentMessage(name, status)})
			score += fieldCloseness(status)
		}
		if in.JobTitle != nil {
			add("job_title", in.JobTitle, employmentFieldStatus(*in.JobTitle, e.Title, e.Employer), e.Title)
		}
		if in.Employer != nil {
			add("employer", in.Employer, employmentFieldStatus(*in.Employer, e.Employer, e.Title), e.Employer)
		}
		if in.Dates != nil {
			add("dates", in.Dates, dateStatus(*in.Dates, e.Dates), e.Dates)
		}
		return fields, score
	}
	if r.Selected == 0 {
		best, ties := 0, 0
		for _, e := range r.Entries {
			switch _, score := check(e); {
			case score > best:
				best, ties, r.Selected = score, 0, e.Number
			case score == best && score > 0:
				ties++
			}
		}
		if ties > 0 {
			r.Warnings = append(r.Warnings, "More than one job fits these values. Give the entry number to be sure.")
		}
		if r.Selected == 0 && len(r.Entries) == 1 {
			r.Selected = 1
		}
	}
	if r.Selected == 0 {
		r.OK = false
		r.Message = "This row fits no job on the résumé."
		for _, f := range []struct {
			name  string
			value *string
		}{{"job_title", in.JobTitle}, {"employer", in.Employer}, {"dates", in.Dates}} {
			if f.value == nil {
				continue
			}
			status := FieldNotListed
			if strings.TrimSpace(*f.value) == "" {
				status = FieldEmpty
			}
			r.Fields = append(r.Fields, FormField{Field: f.name, Status: status, Observed: strings.TrimSpace(*f.value), Message: employmentMessage(f.name, status)})
		}
		return r, nil
	}
	entry := r.Entries[r.Selected-1]
	r.Fields, _ = check(entry)
	swapped := 0
	for _, f := range r.Fields {
		r.OK = r.OK && f.Status == FieldMatch
		if f.Status == FieldOther {
			swapped++
		}
	}
	switch {
	case r.OK:
		r.Message = "This row matches the résumé."
	case swapped == 2:
		r.Message = "The form swapped the job title and employer."
	default:
		r.Message = "Correct the fields below."
	}
	if r.Source == "resume" {
		if saved, ok := profileJob(entry, p); ok {
			dates := dateRange(saved.Start, saved.End)
			if entry.Dates != "" && dates != "" && dateStatus(entry.Dates, dates) == FieldDifferent {
				r.Warnings = append(r.Warnings, "The résumé dates this job "+entry.Dates+", but the profile says "+dates+".")
			}
			if !saved.OnResume {
				r.Warnings = append(r.Warnings, "The profile keeps this job off résumés.")
			}
		} else if len(p.Experience) > 0 {
			r.Warnings = append(r.Warnings, "The profile has no job with this title and employer.")
		}
	}
	return r, nil
}

func employmentMessage(field, status string) string {
	switch status {
	case FieldMatch:
		return "Matches the résumé."
	case FieldEmpty:
		return "The form left this field blank."
	case FieldOther:
		if field == "employer" {
			return "The employer field holds the job title."
		}
		return "The job title field holds the employer."
	case FieldPartial:
		return "The form leaves out the part in parentheses."
	case FieldEncoding:
		return "Text conversion changed the spelling. Use the résumé's spelling."
	case FieldEscaped:
		return "The form shows an escaped character. Use the résumé's spelling."
	case FieldPrecision:
		return "The years agree. One side gives months and the other doesn't."
	case FieldNotListed:
		return "The résumé doesn't list this."
	}
	return "Differs from the résumé."
}

// employmentReferences lists the jobs in a parsed résumé, in printed order.
func employmentReferences(lines []ResumeLine, p Profile) []ResumeEmploymentEntry {
	var entries []ResumeEmploymentEntry
	work := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if l.Kind == "heading" {
			work = pipelineSection(l.Text) == "EXPERIENCE"
			continue
		}
		if !work {
			continue
		}
		var e ResumeEmploymentEntry
		switch l.Kind {
		case "roleTitle":
			e.Title = l.Text
			if i+1 < len(lines) && lines[i+1].Kind == "roleEmployer" {
				i++
				e.Employer = lines[i].Text
			}
			if i+1 < len(lines) && lines[i+1].Kind == "roleDates" {
				i++
				e.Dates = lines[i].Text
			}
		case "role":
			for _, f := range skillEmploymentFields(l, p.Experience) {
				switch f.Kind {
				case "roleTitle":
					e.Title = f.Text
				case "roleEmployer":
					e.Employer = f.Text
				case "roleDates":
					e.Dates = f.Text
				case "workHeading":
					// Two commas could split this line in more than one place, so
					// keep it whole instead of guessing.
					e.Title, e.Dates, _ = strings.Cut(f.Text, " | ")
				}
			}
		default:
			continue
		}
		if e.Title == "" && e.Employer == "" {
			continue
		}
		e.Number = len(entries) + 1
		entries = append(entries, e)
	}
	return entries
}

// profileJob finds the profile entry a résumé job came from. Two jobs with the
// same title and employer are told apart by their start.
func profileJob(e ResumeEmploymentEntry, p Profile) (ProfileEntry, bool) {
	best, bestScore := -1, 0
	key := func(s string) string { return normalizeWording(withoutTeam(s)) }
	heading := normalizeWording(e.Title + ", " + e.Employer)
	for i, saved := range p.Experience {
		org, title := key(saved.Org), key(saved.Title)
		score := 0
		switch {
		case org != "" && org == key(e.Employer) && title == key(e.Title):
			score = 4
		case org != "" && title != "" && containsTerm(heading, org) && containsTerm(heading, title):
			score = 2
		default:
			continue
		}
		if start, _, _ := strings.Cut(employmentDateKey(e.Dates), "/"); start != "" && start == saved.Start {
			score++
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return ProfileEntry{}, false
	}
	return p.Experience[best], true
}

// withoutTeam drops a trailing "(Team)" or "(City)".
func withoutTeam(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, " ("); i > 0 && strings.HasSuffix(s, ")") {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// dateStatus compares two date ranges by meaning, so 01/2022 equals Jan 2022.
func dateStatus(observed, expected string) string {
	got, want := cleanField(observed), cleanField(expected)
	switch {
	case strings.EqualFold(got, want):
		return FieldMatch
	case got == "":
		return FieldEmpty
	case want == "":
		return FieldNotListed
	}
	a, b := resumeDateLine.FindStringSubmatch(got), resumeDateLine.FindStringSubmatch(want)
	if a == nil || b == nil {
		return FieldDifferent
	}
	status := FieldMatch
	for i := 1; i <= 2; i++ {
		x, y := employmentDatePart(a[i]), employmentDatePart(b[i])
		switch {
		case x == y:
		case x != "" && y != "" && x[:min(4, len(x))] == y[:min(4, len(y))] && (len(x) == 4 || len(y) == 4):
			status = FieldPrecision
		default:
			return FieldDifferent
		}
	}
	return status
}

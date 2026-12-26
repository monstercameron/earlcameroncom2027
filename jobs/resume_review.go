//go:build !js || !wasm

package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ResumeCheckOptions adds what the tracker knows about the job. The zero value
// is fine: the check then uses the skill lists alone.
type ResumeCheckOptions struct {
	Credentials    []string     // certifications recorded for the job
	MinimumYears   int          // overall experience the posting asks for
	SkillYears     []SkillYears // experience the posting asks for per skill
	ExperienceText string       // the posting's own words on experience
	AsOf           time.Time    // blank means today
}

// SkillYears is a posting's minimum for one skill.
type SkillYears struct {
	Skill string `json:"skill"`
	Years int    `json:"years"`
}

// CheckJobResume checks a résumé against one job, using the skills, minimum
// years and certifications recorded for it.
func (s *Store) CheckJobResume(ctx context.Context, jobID int64, text string) (ResumeCheck, error) {
	var required, preferred, experience string
	var years int
	err := s.conn().QueryRowContext(ctx, `SELECT COALESCE(skills_required,''), COALESCE(skills_preferred,''), COALESCE(experience_required,''), COALESCE(years_min,0) FROM jobs WHERE id=?`, jobID).
		Scan(&required, &preferred, &experience, &years)
	if errors.Is(err, sql.ErrNoRows) {
		return ResumeCheck{}, ErrNotFound
	} else if err != nil {
		return ResumeCheck{}, err
	}
	var reqs []JobRequirement
	err = eachRow(ctx, s.conn(), `SELECT kind, name, required, COALESCE(years,0) FROM job_requirements WHERE job_id=? ORDER BY required DESC, id`, func(rows *sql.Rows) error {
		var r JobRequirement
		if err := rows.Scan(&r.Kind, &r.Name, &r.Required, &r.Years); err != nil {
			return err
		}
		reqs = append(reqs, r)
		return nil
	}, jobID)
	if err != nil {
		return ResumeCheck{}, err
	}
	p, err := s.ReadProfile(ctx)
	if err != nil {
		return ResumeCheck{}, err
	}
	required, preferred, opts := resumeTerms(required, preferred, reqs)
	opts.MinimumYears, opts.ExperienceText, opts.AsOf = years, experience, s.now()
	return CheckResumeWith(text, p, required, preferred, opts), nil
}

// resumeTerms joins the skill lists with the recorded requirements. A
// requirement that is one choice of "two of Go, Rust and C++" isn't added again
// as a skill of its own.
func resumeTerms(required, preferred string, reqs []JobRequirement) (string, string, ResumeCheckOptions) {
	var opts ResumeCheckOptions
	choices := func(text string) map[string]bool {
		out := map[string]bool{}
		for _, phrase := range recordedSkillPhrases(text) {
			if group := namedSkillMinimum(phrase); group != nil {
				for _, option := range group.options {
					out[skillKey(option)] = true
				}
			}
		}
		return out
	}
	inRequired, inPreferred := choices(required), choices(preferred)
	for _, r := range reqs {
		if strings.EqualFold(r.Kind, "certification") {
			opts.Credentials = append(opts.Credentials, r.Name)
		} else if r.Years > 0 && r.Required {
			opts.SkillYears = append(opts.SkillYears, SkillYears{Skill: r.Name, Years: r.Years})
		}
		switch {
		case r.Required && !inRequired[skillKey(r.Name)]:
			required = strings.TrimSpace(required + "\n" + r.Name)
		case !r.Required && !inPreferred[skillKey(r.Name)]:
			preferred = strings.TrimSpace(preferred + "\n" + r.Name)
		}
	}
	return required, preferred, opts
}

// resumeFindings collects what the deeper checks add to a ResumeCheck.
type resumeFindings struct{ errors, warnings, passes []string }

func (f *resumeFindings) errorf(format string, a ...any) {
	f.errors = append(f.errors, fmt.Sprintf(format, a...))
}
func (f *resumeFindings) warnf(format string, a ...any) {
	f.warnings = append(f.warnings, fmt.Sprintf(format, a...))
}
func (f *resumeFindings) passf(format string, a ...any) {
	f.passes = append(f.passes, fmt.Sprintf(format, a...))
}

// reviewResume runs the checks that need the résumé's structure, its dates or
// the drawn page. Only a credential the profile doesn't back is an error: a
// false one can end an application, and the rest is judgement.
func reviewResume(text string, p Profile, required string, evidence ResumeEvidence, layout *resumeLayout, opts ResumeCheckOptions) resumeFindings {
	var f resumeFindings
	day := opts.AsOf
	if day.IsZero() {
		day = time.Now()
	}
	day = reviewDay(day)
	lines := parseResumeFields(text, p)
	f.chronology(lines, p, day)
	f.bareNumbers(lines, p)
	f.credentials(lines, p, opts.Credentials, day)
	f.years(lines, p, required, opts, day)
	f.skillContext(lines, p, evidence)
	f.links(lines, p)
	if layout != nil {
		f.layout(layout)
	}
	return f
}

func jobLabel(e ResumeEmploymentEntry) string {
	if e.Employer == "" {
		return clipText(e.Title, 60)
	}
	return clipText(e.Title+" at "+e.Employer, 60)
}

func monthsText(n int) string {
	if n >= 24 && n%12 == 0 {
		return fmt.Sprintf("%d years", n/12)
	}
	return fmt.Sprintf("%d month%s", n, plural(n))
}

// chronology checks the order and dates of the jobs.
func (f *resumeFindings) chronology(lines []ResumeLine, p Profile, day time.Time) {
	jobs := employmentReferences(lines, p)
	if len(jobs) == 0 {
		return
	}
	asOf := day.Year()*12 + int(day.Month()) - 1
	before := len(f.warnings)

	var previous employmentRecency
	var above string
	for _, j := range jobs {
		rank := printedRecency(j.Dates)
		if rank.year == 0 {
			continue
		}
		if previous.year > 0 && (rank.year > previous.year || rank.year == previous.year && previous.month > 0 && rank.month > previous.month) {
			f.warnf("List jobs newest first: %q is more recent than %q above it.", jobLabel(j), above)
			break
		}
		if rank.year != previous.year || rank.month > 0 {
			previous, above = rank, jobLabel(j)
		}
	}

	type span struct {
		job                             ResumeEmploymentEntry
		start, lateStart, earlyEnd, end int
	}
	var spans []span
	for _, j := range jobs {
		if j.Dates == "" {
			f.warnf("The job %q has no dates. Add the start and end.", jobLabel(j))
			continue
		}
		parts := resumeDateLine.FindStringSubmatch(j.Dates)
		if parts == nil || parts[2] == "" {
			continue
		}
		first, _, okStart := endpointMonths(parts[1], asOf)
		_, last, okEnd := endpointMonths(parts[2], asOf)
		if !okStart || !okEnd {
			continue
		}
		if first > asOf {
			f.warnf("The job %q starts in the future (%s). Check the date.", jobLabel(j), j.Dates)
			continue
		}
		if first > last {
			f.warnf("The job %q ends before it starts (%s). Check the dates.", jobLabel(j), j.Dates)
			continue
		}
		if saved, ok := profileJob(j, p); ok {
			if dates := dateRange(saved.Start, saved.End); dates != "" && dateStatus(j.Dates, dates) == FieldDifferent {
				f.warnf("The résumé dates %q %s, but the Profile says %s.", jobLabel(j), j.Dates, dates)
			}
		}
		start, lateStart, earlyEnd, end, _ := monthRange(j.Dates, asOf)
		spans = append(spans, span{j, start, lateStart, earlyEnd, end})
	}

	// A month or two of handover is normal, and so is a promotion.
	const overlapLimit, gapLimit = 3, 6
	reported := 0
	for i, a := range spans {
		for _, b := range spans[i+1:] {
			if equalResumeText(withoutTeam(a.job.Employer), withoutTeam(b.job.Employer)) {
				continue
			}
			if n := min(a.earlyEnd, b.earlyEnd) - max(a.lateStart, b.lateStart) + 1; n >= overlapLimit && reported < 3 {
				f.warnf("%q and %q overlap by %s. Check the dates, or say one was part-time or contract work.", jobLabel(a.job), jobLabel(b.job), monthsText(n))
				reported++
			}
		}
	}
	slices.SortStableFunc(spans, func(a, b span) int { return a.start - b.start })
	covered := -1
	reported = 0
	for _, s := range spans {
		if gap := s.start - covered - 1; covered >= 0 && gap > gapLimit && reported < 3 {
			f.warnf("There are at least %s between jobs before %q. Be ready to explain the time, or add work that fills it.", monthsText(gap), jobLabel(s.job))
			reported++
		}
		covered = max(covered, s.end)
	}
	if len(spans) > 0 && len(f.warnings) == before {
		f.passf("Jobs run newest first, with dates that fit together.")
	}
	f.recentFirst(lines, jobs)
}

// recentFirst checks that the newest job gets at least as much room as the
// older ones.
func (f *resumeFindings) recentFirst(lines []ResumeLine, jobs []ResumeEmploymentEntry) {
	var counts []int
	work := false
	for _, l := range lines {
		switch {
		case l.Kind == "heading":
			work = pipelineSection(l.Text) == "EXPERIENCE"
		case work && (l.Kind == "role" || l.Kind == "roleTitle"):
			counts = append(counts, 0)
		case work && l.Kind == "bullet" && len(counts) > 0:
			counts[len(counts)-1]++
		}
	}
	if len(counts) != len(jobs) {
		return
	}
	for i := 1; i < len(counts); i++ {
		if counts[i] >= counts[0]+3 {
			f.warnf("%q has %d bullets and the newest job has %d. Give recent work the most room.", jobLabel(jobs[i]), counts[i], counts[0])
			return
		}
	}
}

var (
	plainCount   = regexp.MustCompile(`(?:^|[\s(~])([0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?)(?:\+)?(?:$|[\s),;:.-])`)
	plainYear    = regexp.MustCompile(`^(?:19|20)[0-9]{2}$`)
	anyCount     = regexp.MustCompile(`[0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?`)
	statedYears  = regexp.MustCompile(`(?i)\b([1-9][0-9]?|` + strings.Join(smallNumberWords[1:], "|") + `)\+?\s+years?['’]?\s+(?:of\s+)?(?:(?:overall|professional|work|relevant|industry|hands-on|practical|software|engineering|development)\s+)*experience\b`)
	postingYears = regexp.MustCompile(`(?i)^(?:(?:a |an )?(?:minimum(?: of)?|at least)\s+)?([1-9][0-9]?)\+?\s+years?['’]?\s+(?:of\s+)?(?:(?:professional|hands-on|practical|production|relevant|work)\s+)*(?:experience\s+)?(?:(?:with|in|using|of|developing in|working with)\s+)?([^,;]+?)(?:\s+experience)?(?:\s+(?:required|preferred))?[.!]?$`)
)

// bareNumbers finds counts in job and project bullets that the profile doesn't
// have, such as a team size. Percentages, money and large figures have their own
// check.
func (f *resumeFindings) bareNumbers(lines []ResumeLine, p Profile) {
	if len(p.Experience)+len(p.Projects) == 0 {
		return
	}
	corpus := profileCorpus(p)
	known := map[string]bool{}
	for _, n := range anyCount.FindAllString(corpus, -1) {
		known[strings.ReplaceAll(n, ",", "")] = true
	}
	for i, word := range smallNumberWords {
		if containsTerm(corpus, word) {
			known[strconv.Itoa(i)] = true
		}
	}
	var missing []string
	section := ""
	for _, l := range lines {
		if l.Kind == "heading" {
			section = pipelineSection(l.Text)
		}
		if l.Kind != "bullet" || section != "EXPERIENCE" && section != "PROJECTS" {
			continue
		}
		_, plain := percentageClaims(l.Text)
		plain = figureRe.ReplaceAllString(plain, " ")
		for _, m := range plainCount.FindAllStringSubmatch(plain, -1) {
			n := strings.ReplaceAll(m[1], ",", "")
			if known[n] || plainYear.MatchString(n) || slices.Contains(missing, m[1]) {
				continue
			}
			missing = append(missing, m[1])
		}
	}
	if len(missing) > 0 {
		f.warnf("The Profile doesn't have these numbers from the bullets: %s. Check that each is right.", strings.Join(missing[:min(len(missing), 8)], ", "))
	}
}

// credentials checks every certification the résumé claims against the
// profile, by exact title and status.
func (f *resumeFindings) credentials(lines []ResumeLine, p Profile, recorded []string, day time.Time) {
	if len(p.Experience)+len(p.Skills)+len(p.Education)+len(p.Projects) == 0 {
		return // nothing to compare with yet
	}
	var saved []string
	for _, list := range [][]ProfileEntry{p.Education, p.Skills, p.Experience, p.Projects} {
		for _, e := range list {
			bullets := achievementLines(e.Bullets)
			if e.Section != "skill" && !credentialListLabel.MatchString(normalizeWording(e.Title)) {
				saved = append(saved, e.Title)
				saved = append(saved, bullets...)
				continue
			}
			for _, b := range bullets {
				saved = append(saved, e.Title+": "+b)
			}
		}
	}
	saved = append(saved, splitLines(p.Fields["summary"]+"\n"+p.Fields["headline"]+"\n"+p.Fields["accuracy_notes"])...)

	var printed []string
	section, scope := "", ""
	claimed := map[string]resumeCredential{}
	var order []string
	claim := func(names []string) {
		for _, name := range names {
			if c, ok := namedResumeCredential(name, recorded); ok {
				key := credentialWording(c.Name)
				if _, seen := claimed[key]; !seen {
					order = append(order, key)
				}
				claimed[key] = resumeCredential{Name: c.Name}
			}
		}
	}
	for _, l := range lines {
		if l.Kind == "heading" {
			section, scope = l.Text, ""
			if limitedCredentialHeading.MatchString(l.Text) {
				scope = l.Text + ": "
			}
			continue
		}
		switch l.Kind {
		case "blank", "name", "contact", "roleEmployer", "roleDates":
			continue
		}
		printed = append(printed, scope+l.Text)
		claim(credentialTitles(l, section))
	}
	for _, name := range recorded {
		claim([]string{name})
	}
	savedTitles := []string{}
	for _, l := range saved {
		savedTitles = append(savedTitles, credentialTitles(ResumeLine{"text", l}, "CERTIFICATIONS")...)
	}

	level := func(c resumeCredential, lines []string) credentialLevel {
		best := credentialAbsent
		for _, l := range evidenceLines(strings.Join(lines, "\n")) {
			best = max(best, c.level(l.normalized, day))
		}
		return best
	}
	held := 0
	for _, key := range order {
		c := claimed[key]
		says := level(c, printed)
		if says < credentialHeld {
			continue
		}
		held++
		switch has := level(c, saved); {
		case has == credentialAbsent:
			if near := nearestTitle(c.Name, savedTitles); near != "" {
				f.errorf("Use the credential's exact title: the résumé says %q and the Profile says %q.", c.Name, near)
			} else {
				f.errorf("Remove %q: the Profile has no such credential.", c.Name)
			}
			held--
		case has == credentialMention:
			f.errorf("Don't claim %q: the Profile mentions it without showing it is held now.", c.Name)
			held--
		case says == credentialCurrent && has == credentialHeld:
			f.warnf("The résumé calls %q current. The Profile lists it without a status or expiry date, so check that it is still valid.", c.Name)
		}
	}
	if held > 0 && len(f.errors) == 0 {
		f.passf("Each certification matches its exact title in the Profile.")
	}
}

// credentialTitles splits the certification names out of a line. Outside a
// certification section, only an explicit "Certifications:" list or a headline
// counts, so a bullet about training others isn't read as a claim.
func credentialTitles(l ResumeLine, section string) []string {
	text := l.Text
	label, items := skillLabel(text)
	switch {
	case label != "" && credentialListLabel.MatchString(normalizeWording(label)):
		text = items
	case strings.Contains(section, "CERTIF"), strings.Contains(section, "CREDENTIAL"), strings.Contains(section, "LICENS"), l.Kind == "headline":
	default:
		return nil
	}
	var out []string
	for _, part := range splitOutsideParentheses(text, ",;|\n") {
		part = strings.TrimSpace(part)
		if i := strings.Index(part, " ("); i > 0 {
			part = part[:i]
		}
		out = append(out, part)
	}
	return out
}

// nearestTitle finds the saved credential that shares most words with a claimed
// one, to tell a changed title from an invented one.
func nearestTitle(name string, saved []string) string {
	want := strings.Fields(credentialWording(name))
	best, bestShared := "", 0
	for _, title := range saved {
		if _, ok := namedResumeCredential(title, nil); !ok {
			continue
		}
		shared := 0
		got := strings.Fields(credentialWording(title))
		for _, w := range want {
			if w != "certified" && w != "-" && slices.Contains(got, w) {
				shared++
			}
		}
		if shared > bestShared && 2*shared >= len(want)-1 {
			best, bestShared = title, shared
		}
	}
	return best
}

// years compares the experience the posting asks for, and any the résumé
// states, with the dates in the profile.
func (f *resumeFindings) years(lines []ResumeLine, p Profile, required string, opts ResumeCheckOptions, day time.Time) {
	var all []string
	for _, e := range p.Experience {
		if d := profileDates(e); d != "" {
			all = append(all, d)
		}
	}
	if len(all) == 0 {
		return
	}
	overall := opts.MinimumYears
	skills := slices.Clone(opts.SkillYears)
	for _, phrase := range append(recordedSkillPhrases(required), recordedSkillPhrases(opts.ExperienceText)...) {
		if m := overallYears.FindStringSubmatch(phrase); m != nil {
			n, _ := strconv.Atoi(m[1])
			overall = max(overall, n)
		} else if m := postingYears.FindStringSubmatch(phrase); m != nil {
			n, _ := strconv.Atoi(m[1])
			skill := strings.TrimSpace(m[2])
			// A long tail is a description of a career and not a skill to look up.
			if len(strings.Fields(skill)) > 4 || slices.ContainsFunc(skills, func(s SkillYears) bool { return skillKey(s.Skill) == skillKey(skill) }) {
				continue
			}
			skills = append(skills, SkillYears{skill, n})
		}
	}
	total := calendarFor(all, day)
	if overall > 0 {
		switch {
		case total.possible < overall*12:
			f.warnf("The posting asks for %d years of experience. The dated jobs in the Profile cover %s.", overall, monthsText(total.possible))
		case total.least < overall*12:
			f.warnf("The posting asks for %d years of experience. The Profile may cover it, but some dates have no month.", overall)
		default:
			f.passf("The dated jobs in the Profile cover the %d years the posting asks for.", overall)
		}
	}
	var texts, quotes []string
	for _, l := range lines {
		if l.Kind != "blank" && l.Kind != "heading" && l.Kind != "contact" {
			texts = append(texts, l.Text)
		}
	}
	for _, l := range profileEvidenceLines(p) {
		quotes = append(quotes, l.text)
	}
	for _, m := range statedYears.FindAllStringSubmatch(strings.Join(texts, "\n"), -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			n = slices.Index(smallNumberWords, strings.ToLower(m[1]))
		}
		if n*12 > total.possible {
			f.warnf("The résumé says %q, but the dated jobs in the Profile cover %s.", m[0], monthsText(total.possible))
			break
		}
	}
	for _, s := range skills {
		if s.Years <= 0 || strings.TrimSpace(s.Skill) == "" {
			continue
		}
		saved := explicitSkillDuration(quotes, s.Skill, s.Years)
		claims := explicitSkillDuration(texts, s.Skill, s.Years)
		if saved || !claims && !matchRequirement(profileEvidenceLines(p), s.Skill).Found() {
			continue // backed in words, or already reported as a missing skill
		}
		var used []string
		for _, e := range p.Experience {
			if d := profileDates(e); d != "" && matchRequirement(evidenceLines(e.Title+"\n"+strings.Join(achievementLines(e.Bullets), "\n")), s.Skill).Found() {
				used = append(used, d)
			}
		}
		c := calendarFor(used, day)
		covered := "no dated job in the Profile mentions it"
		if c.possible > 0 {
			covered = "the Profile's jobs that mention it cover " + monthsText(c.possible)
		}
		switch {
		case c.possible >= s.Years*12:
		case claims:
			f.warnf("The résumé claims %d years of %s, but %s.", s.Years, s.Skill, covered)
		default:
			f.warnf("The posting asks for %d years of %s, and %s. Don't state more than that.", s.Years, s.Skill, covered)
		}
	}
}

// profileDates is a saved job's range in the form the calendar reads. A job
// without an end is still running.
func profileDates(e ProfileEntry) string {
	start, end := strings.TrimSpace(e.Start), strings.TrimSpace(e.End)
	if start == "" {
		return ""
	}
	if end == "" {
		end = "present"
	}
	return start + " to " + end
}

// skillContext separates skills the résumé shows in work from ones it only
// lists.
func (f *resumeFindings) skillContext(lines []ResumeLine, p Profile, evidence ResumeEvidence) {
	var work, listed []string
	section := ""
	for _, l := range lines {
		if l.Kind == "heading" {
			section = pipelineSection(l.Text)
			continue
		}
		switch {
		case l.Kind == "bullet" && section != "SKILLS" && section != "SUMMARY",
			section == "PROJECTS" && l.Kind == "text", section == "EXPERIENCE" && (l.Kind == "text" || l.Kind == "roleTitle"):
			work = append(work, l.Text)
		case section == "SKILLS" && l.Kind != "blank":
			for _, group := range inlineSkillGroups(l.Text) {
				label, items := skillLabel(group)
				if credentialListLabel.MatchString(normalizeWording(label)) {
					continue // checked by exact title
				}
				listed = append(listed, splitOutsideParentheses(items, ",")...)
			}
		}
	}
	shown := evidenceLines(strings.Join(work, "\n"))
	var bare []string
	checked := 0
	for _, r := range evidence.Requirements {
		if r.Priority != "Required" {
			continue
		}
		if len(r.ContextFields) > 0 && !r.Found() {
			f.warnf("%q appears only in the %s, which doesn't show experience with it.", r.Requirement, strings.Join(r.ContextFields, " and "))
		}
		if !r.Found() || r.Count != nil {
			continue
		}
		if _, ok := namedResumeCredential(r.Requirement, nil); ok {
			continue
		}
		checked++
		if !matchRequirement(shown, r.Requirement).Found() {
			bare = append(bare, r.Requirement)
		}
	}
	if len(bare) > 0 {
		f.warnf("The résumé lists these required skills but no job or project bullet shows them in use: %s.", strings.Join(bare, "; "))
	} else if checked > 0 {
		f.passf("Every matched required skill is shown in a job or project bullet.")
	}

	if len(p.Skills)+len(p.Experience) == 0 {
		return
	}
	saved, corpus := profileEvidenceLines(p), profileCorpus(p)
	// "REST APIs" is backed by a profile that says "REST" and "API", so an item
	// counts as unknown only when one of its words is nowhere in the profile.
	known := func(item string) bool {
		words := strings.FieldsFunc(normalizeWording(item), func(r rune) bool { return strings.ContainsRune(" /&-()", r) })
		for _, w := range words {
			if w != "and" && w != "or" && !containsTerm(corpus, w) && !containsTerm(corpus, w+"s") && !containsTerm(corpus, strings.TrimSuffix(w, "s")) {
				return false
			}
		}
		return len(words) > 0
	}
	var unknown []string
	for _, item := range listed {
		item = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(item), "."))
		plain := withoutTeam(item)
		if plain == "" || matchRequirement(saved, item).Found() || matchRequirement(saved, plain).Found() || known(plain) || slices.Contains(unknown, plain) {
			continue
		}
		unknown = append(unknown, plain)
	}
	if len(unknown) > 0 {
		more := ""
		if n := len(unknown) - 10; n > 0 {
			unknown, more = unknown[:10], fmt.Sprintf(" and %d more", n)
		}
		f.warnf("The Profile doesn't show these listed skills: %s%s. Add them there if they are true, or take them off.", strings.Join(unknown, ", "), more)
	}
}

var placeholderLink = regexp.MustCompile(`(?i)(?:your-?name|user-?name|your-?handle|first-?last|/in/?$|xxx)`)

// links checks the web addresses a reader would click or type.
func (f *resumeFindings) links(lines []ResumeLine, p Profile) {
	saved := map[string]string{}
	for _, key := range []string{"website", "github", "linkedin"} {
		if host, _ := linkParts(p.Fields[key]); host != "" {
			saved[host] = strings.TrimSpace(p.Fields[key])
		}
	}
	before, found := len(f.warnings), 0
	header := true
	for _, l := range lines {
		if l.Kind == "heading" {
			header = false
		}
		if header {
			for _, field := range strings.FieldsFunc(l.Text, func(r rune) bool { return r == '|' || r == '·' || r == '•' }) {
				switch label := strings.ToLower(strings.TrimSpace(field)); label {
				case "github", "linkedin", "website", "portfolio":
					f.warnf("The contact line says %q without an address. Print the full link, since the word alone isn't clickable.", strings.TrimSpace(field))
				}
			}
		}
		valid := resumeWebLinks(l.Text)
		for _, loc := range addressToken.FindAllStringIndex(l.Text, -1) {
			token := l.Text[loc[0]:loc[1]]
			lower := strings.ToLower(token)
			if !strings.Contains(token, "://") && !strings.HasPrefix(lower, "www.") {
				continue
			}
			if !slices.ContainsFunc(valid, func(v resumeWebLink) bool { return v.start < loc[1] && v.end > loc[0] }) {
				f.warnf("%q isn't a working web address. Check it for typing mistakes.", clipText(token, 80))
			}
		}
		for _, link := range valid {
			visible := l.Text[link.start:link.end]
			host, path := linkParts(visible)
			if dottedTechnology(host) || !strings.Contains(visible, "/") && l.Kind != "contact" {
				continue // a dotted name such as Node.js in a sentence
			}
			found++
			switch {
			case strings.HasPrefix(strings.ToLower(visible), "http://"):
				f.warnf("Use https for %q, so browsers don't warn the reader.", clipText(visible, 80))
			case strings.TrimRight(visible, ".,;:!") != visible:
				f.warnf("Remove the punctuation at the end of the link %q. It becomes part of the address.", clipText(visible, 80))
			case placeholderLink.MatchString(host + path):
				f.warnf("%q looks like an unfinished link.", clipText(visible, 80))
			}
			if want := saved[host]; header && want != "" {
				if _, wantPath := linkParts(want); wantPath != path {
					f.warnf("The link %q differs from the one in the Profile (%s).", clipText(visible, 80), clipText(want, 80))
				}
			}
		}
	}
	if found > 0 && len(f.warnings) == before {
		f.passf("Web links are complete and well formed.")
	}
}

// linkParts gives the host without "www." and the path without a final slash.
func linkParts(link string) (host, path string) {
	link = strings.ToLower(strings.TrimSpace(link))
	if webLinkTarget(link) == "" {
		return "", ""
	}
	if _, rest, ok := strings.Cut(link, "://"); ok {
		link = rest
	}
	host, path, _ = strings.Cut(strings.TrimPrefix(link, "www."), "/")
	return host, strings.TrimRight(path, "/")
}

// layout judges the drawn PDF: lines that waste space, links that break and
// what a reader sees first.
func (f *resumeFindings) layout(r *resumeLayout) {
	var orphans []string
	for _, l := range r.lines {
		if n := len(l.rows); l.Kind == "bullet" && n > 1 && len(strings.Fields(l.rows[n-1])) == 1 {
			orphans = append(orphans, strings.TrimSpace(l.rows[n-1]))
		}
		for _, link := range resumeWebLinks(l.Text) {
			visible := pdfSafeText(l.Text[link.start:link.end])
			if len(l.rows) > 1 && !slices.ContainsFunc(l.rows, func(row string) bool { return strings.Contains(row, visible) }) && strings.Contains(visible, "/") {
				f.warnf("The link %q breaks across two lines in the PDF. Shorten it or move it.", clipText(visible, 80))
			}
		}
	}
	switch n := len(orphans); {
	case n == 1:
		f.warnf("One bullet leaves a single word (%q) on its last line in the PDF. Trim it to save a line.", orphans[0])
	case n > 1:
		f.warnf("%d bullets leave a single word on their last line in the PDF (%s). Trim them to save %d lines.", n, strings.Join(orphans[:min(n, 5)], ", "), n)
	default:
		f.passf("No bullet leaves a single word on its last line.")
	}

	// Recruiters decide on the top of page 1, so the work itself should start
	// there.
	third := r.pageHeight / 3
	section, words, total, summaryRows := "", 0, 0, 0
	hasWork, workAtTop := false, false
	for _, l := range r.lines {
		n := len(strings.Fields(l.Text))
		total += n
		if l.Kind == "heading" {
			section = pipelineSection(l.Text)
		} else if section == "SUMMARY" {
			summaryRows += len(l.rows)
		}
		isWork := l.Kind != "heading" && (section == "EXPERIENCE" || section == "PROJECTS")
		hasWork = hasWork || isWork
		if l.page == 1 && l.top < third {
			words += n
			workAtTop = workAtTop || isWork
		}
	}
	before := len(f.warnings)
	if summaryRows > 5 {
		f.warnf("The summary takes %d lines in the PDF. Keep it to three or four.", summaryRows)
	}
	if hasWork && !workAtTop {
		f.warnf("No job or project shows in the top third of page 1. Shorten what comes before the first one.")
	}
	if total > 150 && words < 40 {
		f.warnf("The top third of page 1 has only %d words. Use that space for the strongest evidence.", words)
	}
	if hasWork && len(f.warnings) == before {
		f.passf("The top third of page 1 already shows real work.")
	}
}

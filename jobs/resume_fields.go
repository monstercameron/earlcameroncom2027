//go:build !js || !wasm

package jobs

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// This file reads a résumé into the fields an employer's form asks for: each
// job's title, employer and dates, and each school's name, program and dates.
// ParseResume stays as it is for the renderers, which only need one kind per
// printed line.

// A date endpoint, as resumeDateLine accepts it.
const (
	resumeYear         = `(?:19|20)\d{2}`
	resumeMonthNumber  = `(?:0?[1-9]|1[0-2])`
	resumeDateEndpoint = `(?:` + resumeMonthNumber + `/` + resumeYear + `|` + resumeYear + `/` + resumeMonthNumber + `|(?:[a-z]{3,9}\.?\s+)?` + resumeYear + `(?:-(?:0[1-9]|1[0-2]))?)`
)

func equalResumeText(a, b string) bool {
	return strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

func pipelineSection(heading string) string {
	switch {
	case strings.Contains(heading, "EXPERIENCE"), isWorkHistoryHeading(heading):
		return "EXPERIENCE"
	case strings.Contains(heading, "SKILLS"):
		return "SKILLS"
	case strings.Contains(heading, "SUMMARY"):
		return "SUMMARY"
	case strings.Contains(heading, "PROJECTS"):
		return "PROJECTS"
	case strings.Contains(heading, "EDUCATION"):
		return "EDUCATION"
	}
	return ""
}

func splitEmploymentHeading(line, org string) []ResumeLine {
	info, dates, ok := strings.Cut(line, " | ")
	if (ok && !resumeDateLine.MatchString(dates)) || (!ok && org == "") {
		return nil
	}
	var title, company string
	if org != "" {
		if i := strings.LastIndex(info, ", "+org); i >= 0 {
			rest := info[i+2+len(org):]
			if rest == "" || (ok && strings.ContainsAny(rest[:1], " (,")) || (strings.HasPrefix(rest, " (") && strings.HasSuffix(rest, ")")) {
				title, company = info[:i], info[i+2:]
			}
		}
	}
	if !ok && title == "" {
		return nil // splitting an undated identity requires its verified employer
	}
	if title == "" {
		depth, split := 0, -1
		for i, r := range info {
			switch r {
			case '(':
				depth++
			case ')':
				depth--
			case ',':
				if depth == 0 && strings.HasPrefix(info[i:], ", ") {
					if split >= 0 {
						return nil
					}
					split = i
				}
			}
			if depth < 0 {
				return nil
			}
		}
		if depth == 0 && split >= 0 {
			title, company = info[:split], info[split+2:]
		}
	}
	if strings.TrimSpace(title) == "" || strings.TrimSpace(company) == "" {
		return nil
	}
	fields := []ResumeLine{{"roleTitle", title}, {"roleEmployer", company}}
	if ok {
		fields = append(fields, ResumeLine{"roleDates", dates})
	}
	return fields
}

func possibleRoleField(line ResumeLine) bool {
	return line.Kind == "text" || (line.Kind == "heading" && !standardHeadings[line.Text])
}

func parseResumeFields(text string, p Profile) []ResumeLine {
	text = norm.NFC.String(strings.ReplaceAll(text, "\r\n", "\n"))
	var out []ResumeLine
	seenHeading, seenContact := false, false
	var indented []bool
	inProjects, inSkills := false, false
	head := 0
	for _, raw := range resumeSourceLines(text, p, false) {
		s := strings.TrimSpace(raw)
		indented = append(indented, strings.HasPrefix(raw, "  "))
		switch {
		case s == "":
			out = append(out, ResumeLine{Kind: "blank"})
		case inProjects && strings.HasPrefix(raw, "  ") && len(out) > 0 && (out[len(out)-1].Kind == "text" || out[len(out)-1].Kind == "role") && !strings.HasPrefix(s, "- ") && !strings.HasPrefix(s, "• ") && !strings.HasPrefix(s, "* "):
			out = append(out, ResumeLine{"projectDetails", s})
		case len(out) > 0 && out[len(out)-1].Kind == "heading" && strings.HasSuffix(out[len(out)-1].Text, "SUMMARY") && isHeading(s) && !standardHeadings[s]:
			out = append(out, ResumeLine{"text", s})
		case inSkills && !standardHeadings[strings.ToUpper(strings.TrimSuffix(s, ":"))] && skillListLine(s, p.Skills):
			if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "• ") || strings.HasPrefix(s, "* ") {
				_, s, _ = strings.Cut(s, " ")
				s = strings.TrimSpace(s)
			}
			out = append(out, ResumeLine{"skillGroup", s})
		case standardHeadings[strings.ToUpper(strings.TrimSuffix(s, ":"))] || ((seenHeading || seenContact) && isHeading(s) && !wellKnownAcronyms[s]):
			seenHeading = true
			inProjects = strings.Contains(strings.ToUpper(s), "PROJECT")
			inSkills = pipelineSection(strings.ToUpper(s)) == "SKILLS"
			out = append(out, ResumeLine{"heading", strings.ToUpper(strings.TrimSuffix(s, ":"))})
		case !seenHeading && head == 0:
			head++
			out = append(out, ResumeLine{"name", s})
		case !seenHeading && isResumeContactLine(s):
			seenContact = true
			head++
			out = append(out, ResumeLine{"contact", s})
		case !seenHeading:
			head++
			out = append(out, ResumeLine{"headline", s})
		case strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "• ") || strings.HasPrefix(s, "* "):
			out = append(out, ResumeLine{"bullet", strings.TrimSpace(s[strings.Index(s, " "):])})
		case strings.Contains(s, " | "):
			out = append(out, ResumeLine{"role", s})
		default:
			out = append(out, ResumeLine{"text", s})
		}
	}
	// An indented employer immediately between a title and its first bullet
	// marks an undated role. Do this before expansion changes raw line indexes.
	inWork := false
	for i := 0; i < len(out); i++ {
		if inWork && i+2 < len(out) && possibleRoleField(out[i]) && possibleRoleField(out[i+1]) &&
			indented[i+1] && !indented[i] && out[i+2].Kind == "bullet" {
			out[i].Kind, out[i+1].Kind = "roleTitle", "roleEmployer"
			i++
			continue
		}
		if out[i].Kind == "heading" {
			inWork = pipelineSection(out[i].Text) == "EXPERIENCE"
		}
	}
	out = expandResumeEducation(out, indented, p.Education)
	out = expandEmploymentStacks(out, p.Experience)
	out = joinSkillRows(out)
	// Recognize titles, employers and dates already on separate lines, including
	// an uppercase company name. Use only complete three-field blocks.
	inExperience := false
	for i := 0; i < len(out); i++ {
		if inExperience && i+2 < len(out) && possibleRoleField(out[i]) && possibleRoleField(out[i+1]) && resumeDateLine.MatchString(out[i+2].Text) {
			out[i].Kind, out[i+1].Kind, out[i+2].Kind = "roleTitle", "roleEmployer", "roleDates"
			i += 2
			continue
		}
		if out[i].Kind == "heading" {
			inExperience = pipelineSection(out[i].Text) == "EXPERIENCE"
		}
	}
	return out
}

// A pipe separates project metadata in saved résumés. The Profile renderer
// also supports a parenthesized portfolio URL. Ordinary title parentheses
// remain part of the name.
func projectFields(heading string) (string, string) {
	title, details, found := strings.Cut(heading, " | ")
	if !found && strings.HasSuffix(heading, ")") {
		if i := strings.LastIndex(heading, " ("); i > 0 {
			candidate := heading[i+2 : len(heading)-1]
			if len(strings.Fields(candidate)) == 1 && !dottedTechnology(candidate) && projectAddressField(candidate) {
				title, details = heading[:i], candidate
			}
		}
	}
	if strings.TrimSpace(title) == "" || strings.TrimSpace(details) == "" {
		return heading, ""
	}
	return strings.TrimSpace(title), strings.TrimSpace(details)
}

type resumeEducation struct {
	program, school, dates string
}

var courseworkTitle = regexp.MustCompile(`(?i)^(?:(?:undergraduate|graduate|postgraduate|university|college|relevant|completed|additional) )*coursework\b`)

func (e resumeEducation) fields() []ResumeLine {
	if courseworkTitle.MatchString(e.program) {
		fields := []ResumeLine{{"educationSchool", e.school}}
		if e.dates != "" {
			fields = append(fields, ResumeLine{"educationDates", e.dates})
		}
		return append(fields, ResumeLine{"educationCoursework", e.program})
	}
	fields := []ResumeLine{{"educationSchool", e.school}, {"educationProgram", e.program}}
	if e.dates != "" {
		fields = append(fields, ResumeLine{"educationDates", e.dates})
	}
	return fields
}

// Read the field kinds emitted by fields. An education description follows
// any date so a résumé importer can keep it with its own school.
func educationRecordAt(lines []ResumeLine, i int) (resumeEducation, int) {
	last := i
	e := resumeEducation{school: lines[i].Text}
	for last+1 < len(lines) {
		next := lines[last+1]
		switch next.Kind {
		case "educationProgram", "educationCoursework":
			e.program = next.Text
		case "educationDates":
			e.dates = next.Text
		default:
			return e, last
		}
		last++
	}
	return e, last
}

var schoolWord = regexp.MustCompile(`(?i)(?:^|[^\pL])(university|college|institute|academy|school|polytechnic|conservatory|universidad|universität|université)(?:$|[^\pL])`)

var programWord = regexp.MustCompile(`\b(?i:bachelor|master|associate|doctor|doctorate|diploma|certificate|certification|coursework|course|training|apprenticeship)\b|\b(?:[BMA]\.?[AS]|MBA|BSc|MSc|GED|Ph\.?D)\b`)

var expectedEducationRange = regexp.MustCompile(`(?i)^(` + resumeDateEndpoint + `)\s*(?:[-–—]|to)\s*(?:expected|anticipated|projected)\s+(` + resumeDateEndpoint + `)$`)

func educationDateValue(s string) (value string, expected bool) {
	s = strings.TrimSpace(s)
	if parts := expectedEducationRange.FindStringSubmatch(s); parts != nil {
		return parts[1] + " – " + parts[2], true
	}
	label, rest, _ := strings.Cut(s, " ")
	switch strings.ToLower(label) {
	case "expected", "anticipated", "projected":
		return strings.TrimSpace(rest), true
	case "completed", "graduated":
		return strings.TrimSpace(rest), false
	}
	return strings.TrimSpace(s), false
}

func educationDate(s string) bool {
	value, _ := educationDateValue(s)
	return resumeDateLine.MatchString(value)
}

// A comma can belong to either field. Split only at a unique boundary
// supported by the profile or by a program and institution on opposite sides.
func combinedEducation(heading string, entries []ProfileEntry) (resumeEducation, bool) {
	parts := strings.Split(heading, " | ")
	dates := ""
	if n := len(parts); n > 1 && educationDate(parts[n-1]) {
		dates, parts = parts[n-1], parts[:n-1]
	}
	if len(parts) == 2 {
		e, ok := orderedEducation(parts[0], parts[1], entries, false)
		e.dates = dates
		return e, ok
	}
	if len(parts) != 1 {
		return resumeEducation{}, false
	}
	name := parts[0]
	var known resumeEducation
	for _, e := range entries {
		if e.Org != "" && (equalResumeText(name, e.Title+", "+e.Org) || equalResumeText(name, e.Org+", "+e.Title)) {
			next := resumeEducation{e.Title, e.Org, dates}
			if known.program != "" && (!equalResumeText(known.program, e.Title) || !equalResumeText(known.school, e.Org)) {
				return resumeEducation{}, false
			}
			known = next
		}
	}
	if known.program != "" {
		return known, true
	}
	parts = strings.Split(name, ", ")
	var found resumeEducation
	for i := 1; i < len(parts); i++ {
		left, right := strings.Join(parts[:i], ", "), strings.Join(parts[i:], ", ")
		switch {
		case programWord.MatchString(parts[0]) && schoolWord.MatchString(parts[i]):
			if found.program != "" {
				return resumeEducation{}, false
			}
			found = resumeEducation{left, right, dates}
		case schoolWord.MatchString(parts[0]) && programWord.MatchString(parts[i]):
			if found.program != "" {
				return resumeEducation{}, false
			}
			found = resumeEducation{right, left, dates}
		}
	}
	return found, found.program != ""
}

// Prefer an exact Profile pair, including unpublished credentials, before
// using words such as College and Bachelor to distinguish the fields.
func orderedEducation(first, second string, entries []ProfileEntry, indented bool) (resumeEducation, bool) {
	var forward, reverse bool
	for _, entry := range entries {
		forward = forward || (equalResumeText(first, entry.Org) && equalResumeText(second, entry.Title))
		reverse = reverse || (equalResumeText(second, entry.Org) && equalResumeText(first, entry.Title))
	}
	if !forward && !reverse {
		forward = schoolWord.MatchString(first) && programWord.MatchString(second)
		reverse = schoolWord.MatchString(second) && programWord.MatchString(first)
	}
	switch {
	case forward && reverse:
		return resumeEducation{}, false
	case reverse:
		return resumeEducation{school: second, program: first}, true
	case forward || indented:
		return resumeEducation{school: first, program: second}, true
	}
	return resumeEducation{}, false
}

// A tab or spaced pipe can separate a field from its graduation date. Leave
// other compound lines available to the general importer with their text intact.
func educationStackField(l ResumeLine) (name, dates string) {
	if !possibleRoleField(l) && l.Kind != "role" {
		return "", ""
	}
	name = l.Text
	before, after, split := strings.Cut(name, " | ")
	if !split {
		before, after, split = strings.Cut(name, "\t")
	}
	if split {
		name, dates = strings.TrimSpace(before), strings.TrimSpace(after)
		if !educationDate(dates) {
			return "", ""
		}
	}
	if educationDate(name) {
		return "", ""
	}
	return name, dates
}

func stackedEducation(lines []ResumeLine, indented []bool, i int, entries []ProfileEntry) (resumeEducation, int, bool) {
	first, dates := educationStackField(lines[i])
	next := i + 1
	if first == "" || next >= len(lines) {
		return resumeEducation{}, i, false
	}
	standaloneDate := func(j int) bool {
		return j < len(lines) && possibleRoleField(lines[j]) && educationDate(lines[j].Text)
	}
	if dates == "" && standaloneDate(next) {
		dates = lines[next].Text
		next++
	}
	if next >= len(lines) {
		return resumeEducation{}, i, false
	}
	second, otherDate := educationStackField(lines[next])
	isCoursework := lines[next].Kind == "bullet" && courseworkTitle.MatchString(lines[next].Text)
	if isCoursework {
		second = lines[next].Text
	}
	if second == "" || (dates != "" && otherDate != "") {
		return resumeEducation{}, i, false
	}
	e, ok := orderedEducation(first, second, entries, indented[next])
	if !ok || (isCoursework && e.program != second) {
		return resumeEducation{}, i, false
	}
	if dates == "" {
		dates = otherDate
	}
	if standaloneDate(next + 1) {
		if dates != "" {
			return resumeEducation{}, i, false
		}
		next++
		dates = lines[next].Text
	}
	e.dates = dates
	return e, next, true
}

// Format the education section before employment expansion changes line indexes.
// A two-space program indent is the plain export's field delimiter for unusual
// school names, coursework and training providers.
func expandResumeEducation(lines []ResumeLine, indented []bool, entries []ProfileEntry) []ResumeLine {
	var out []ResumeLine
	inEducation := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if inEducation && !standardHeadings[l.Text] {
			if l.Kind == "role" || l.Kind == "text" {
				if e, ok := combinedEducation(l.Text, entries); ok {
					out = append(out, e.fields()...)
					continue
				}
			}
			if e, end, ok := stackedEducation(lines, indented, i, entries); ok {
				out = append(out, e.fields()...)
				i = end
				continue
			}
		}
		if l.Kind == "heading" {
			inEducation = pipelineSection(l.Text) == "EDUCATION"
		}
		out = append(out, l)
	}
	return out
}

// Dates are compared at their printed precision. Month names, ISO months
// and different range separators can describe the same saved employment.
func employmentDateKey(dates string) string {
	parts := resumeDateLine.FindStringSubmatch(strings.TrimSpace(dates))
	if parts == nil {
		return normalizeWording(dates)
	}
	return employmentDatePart(parts[1]) + "/" + employmentDatePart(parts[2])
}

func employmentDatePart(text string) string {
	text = strings.ReplaceAll(strings.TrimSpace(text), ".", "")
	switch strings.ToLower(text) {
	case "now", "current", "present":
		return "present"
	case "":
		return ""
	}
	if strings.HasPrefix(strings.ToLower(text), "sept ") {
		text = "Sep " + text[5:]
	}
	for _, layout := range []string{"Jan 2006", "January 2006", "2006-01", "1/2006", "2006/1"} {
		if t, err := time.Parse(layout, text); err == nil {
			return t.Format("2006-01")
		}
	}
	return strings.ToLower(text)
}

// A saved title can name its team in parentheses before the employer.
func qualifiedTitleAtEmployer(name, title, org string) bool {
	role, ok := strings.CutSuffix(name, ", "+org)
	if !ok {
		return false
	}
	qualifier, ok := strings.CutPrefix(role, title+" (")
	if !ok {
		return false
	}
	qualifier, ok = strings.CutSuffix(qualifier, ")")
	return ok && strings.TrimSpace(qualifier) != "" && !strings.ContainsAny(qualifier, "()")
}

// Some saved résumés use pipes between all three fields. Require a profile
// match so that a location or department is never mistaken for an employer.
func profilePipeRole(line ResumeLine, profile []ProfileEntry) []ResumeLine {
	if line.Kind != "role" {
		return nil
	}
	parts := strings.Split(line.Text, " | ")
	if len(parts) != 3 || !resumeDateLine.MatchString(parts[2]) {
		return nil
	}
	for _, e := range profile {
		if e.Org != "" && equalResumeText(e.Title, parts[0]) && equalResumeText(e.Org, parts[1]) {
			return []ResumeLine{{"roleTitle", parts[0]}, {"roleEmployer", parts[1]}, {"roleDates", parts[2]}}
		}
	}
	return nil
}

func nextResumeContent(lines []ResumeLine, i int) int {
	for i < len(lines) && lines[i].Kind == "blank" {
		i++
	}
	return i
}

func splitDatedRole(text string) (string, string, bool) {
	title, dates, ok := strings.Cut(text, " | ")
	if !ok || strings.TrimSpace(title) == "" || !resumeDateLine.MatchString(dates) {
		return "", "", false
	}
	return strings.TrimSpace(title), dates, true
}

type stackedRole struct {
	title, dates string
	bullets, end int
}

func stackedRoleAt(lines []ResumeLine, i int, company string, profile []ProfileEntry) (stackedRole, bool) {
	if i >= len(lines) {
		return stackedRole{}, false
	}
	line := lines[i]
	var title, dates string
	next := i + 1
	switch {
	case line.Kind == "role":
		var ok bool
		title, dates, ok = splitDatedRole(line.Text)
		if !ok {
			return stackedRole{}, false
		}
	case possibleRoleField(line):
		next = nextResumeContent(lines, next)
		if next >= len(lines) || !resumeDateLine.MatchString(lines[next].Text) {
			return stackedRole{}, false
		}
		title, dates = line.Text, lines[next].Text
		next++
	default:
		return stackedRole{}, false
	}
	// A comma can introduce the next employer. It belongs to a stacked
	// title only when the profile supplies that complete title here.
	if strings.Contains(title, ", ") {
		known := false
		for _, e := range profile {
			if equalResumeText(e.Org, company) && equalResumeText(e.Title, title) {
				known = true
				break
			}
		}
		if !known {
			return stackedRole{}, false
		}
	}
	bullets := nextResumeContent(lines, next)
	if bullets >= len(lines) || lines[bullets].Kind != "bullet" {
		return stackedRole{}, false
	}
	end := bullets + 1
	for end < len(lines) && (lines[end].Kind == "bullet" || lines[end].Kind == "blank") {
		end++
	}
	return stackedRole{title, dates, bullets, end}, true
}

func employerStack(lines []ResumeLine, i int, profile []ProfileEntry) ([]ResumeLine, int) {
	line := lines[i]
	company := line.Text
	var overall string
	if line.Kind == "role" {
		var ok bool
		company, overall, ok = splitDatedRole(company)
		if !ok {
			return nil, i
		}
	} else if !possibleRoleField(line) {
		return nil, i
	}
	label, name, labelled := strings.Cut(company, ":")
	labelled = labelled && (strings.EqualFold(label, "Company") || strings.EqualFold(label, "Employer"))
	if labelled {
		company = strings.TrimSpace(name)
	}
	if company == "" || resumeDateLine.MatchString(company) {
		return nil, i
	}
	known := false
	for _, e := range profile {
		if equalResumeText(company, e.Org) {
			known = true
			break
		}
	}
	if !labelled && !known {
		for _, e := range profile {
			if equalResumeText(company, e.Title) {
				return nil, i
			}
		}
	}
	next := nextResumeContent(lines, i+1)
	var roles []stackedRole
	for {
		role, ok := stackedRoleAt(lines, next, company, profile)
		if !ok {
			break
		}
		roles = append(roles, role)
		next = role.end
	}
	if len(roles) == 0 || (!labelled && !known && len(roles) < 2) {
		return nil, i
	}
	if !labelled && !known && overall != "" {
		// A shared company tenure must span the role dates. A title without
		// bullets followed by unrelated positions is not an employer label.
		full := strings.SplitN(employmentDateKey(overall), "/", 2)
		if len(full) != 2 || full[1] == "" {
			return nil, i
		}
		startMatch, endMatch := false, false
		for _, role := range roles {
			a, b, _ := strings.Cut(employmentDateKey(role.dates), "/")
			startMatch = startMatch || a == full[0]
			endMatch = endMatch || b == full[1]
		}
		if !startMatch || !endMatch {
			return nil, i
		}
	}
	var out []ResumeLine
	for _, role := range roles {
		out = append(out, ResumeLine{"roleTitle", role.title}, ResumeLine{"roleEmployer", company}, ResumeLine{"roleDates", role.dates})
		out = append(out, lines[role.bullets:role.end]...)
	}
	return out, next
}

// Repeating the shared employer gives each dated position a complete record.
// An unlabelled employer with no profile match requires multiple dated roles.
func expandEmploymentStacks(lines []ResumeLine, profile []ProfileEntry) []ResumeLine {
	var out []ResumeLine
	inExperience := false
	for i := 0; i < len(lines); {
		line := lines[i]
		if inExperience && !standardHeadings[line.Text] {
			if fields := profilePipeRole(line, profile); len(fields) > 0 {
				out = append(out, fields...)
				i++
				continue
			}
			if records, end := employerStack(lines, i, profile); len(records) != 0 {
				out = append(out, records...)
				i = end
				continue
			}
		}
		if line.Kind == "heading" {
			inExperience = pipelineSection(line.Text) == "EXPERIENCE"
		}
		out = append(out, line)
		i++
	}
	return out
}

// Some base résumés place dates between the title and the employer. Use
// explicit labels or the profile to resolve which side is the employer.
// Returning the last field even on ambiguity prevents a later bullet from
// being attached to the previous job during import.
func dateBetweenEmploymentFields(lines []ResumeLine, i int, profile []ProfileEntry) (title, employer, dates string, end int) {
	if !possibleRoleField(lines[i]) {
		return "", "", "", i
	}
	middle := nextResumeContent(lines, i+1)
	if middle >= len(lines) || !resumeDateLine.MatchString(lines[middle].Text) {
		return "", "", "", i
	}
	last := nextResumeContent(lines, middle+1)
	if last >= len(lines) || !possibleRoleField(lines[last]) {
		return "", "", "", i
	}
	bullet := nextResumeContent(lines, last+1)
	if bullet >= len(lines) || lines[bullet].Kind != "bullet" {
		return "", "", "", i
	}
	a, b := lines[i].Text, lines[last].Text
	dates = lines[middle].Text
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		titleLabel, t, hasTitle := strings.Cut(pair[0], ": ")
		orgLabel, org, hasOrg := strings.Cut(pair[1], ": ")
		if hasTitle && hasOrg && (strings.EqualFold(titleLabel, "Job title") || strings.EqualFold(titleLabel, "Title")) &&
			(strings.EqualFold(orgLabel, "Employer") || strings.EqualFold(orgLabel, "Company")) && strings.TrimSpace(t) != "" && strings.TrimSpace(org) != "" {
			return strings.TrimSpace(t), strings.TrimSpace(org), dates, last
		}
		for _, e := range profile {
			if e.Org == "" || !equalResumeText(pair[0], e.Title) {
				continue
			}
			if !equalResumeText(pair[1], e.Org) && (e.Place == "" || !equalResumeText(pair[1], e.Org+", "+e.Place)) {
				continue
			}
			if d := dateRange(e.Start, e.End); d != "" && employmentDateKey(d) != employmentDateKey(dates) {
				continue
			}
			if employer != "" && (!equalResumeText(title, pair[0]) || !equalResumeText(employer, e.Org)) {
				return "", "", "", last
			}
			title, employer = pair[0], e.Org
		}
	}
	return title, employer, dates, last
}

// A list of uppercase technologies can look like a new section heading.
// Retain actual section headings, including headings not used by the tracker.
func skillListLine(text string, profile []ProfileEntry) bool {
	if !isHeading(text) || wellKnownAcronyms[text] {
		return true
	}
	parts := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '/' })
	acronyms := len(parts) > 1
	for _, part := range parts {
		term := strings.TrimSpace(part)
		if len(term) > 5 || strings.IndexFunc(term, func(r rune) bool { return r < 'A' || r > 'Z' }) >= 0 {
			acronyms = false
		}
		if len(parts) > 1 && wellKnownAcronyms[term] {
			return true
		}
		for _, entry := range profile {
			for _, item := range splitItems(entry.Bullets) {
				if strings.EqualFold(term, item) {
					return true
				}
			}
		}
	}
	return acronyms
}

func skillLabel(text string) (label, items string) {
	// Skip colons that belong to a URL, a C++ qualified name, or a tool.
	for i, r := range text {
		if r == ':' && i > 0 && (i+1 == len(text) || strings.HasPrefix(text[i+1:], " ") || strings.HasPrefix(text[i+1:], "\t")) {
			return strings.TrimSpace(text[:i]), strings.TrimSpace(text[i+1:])
		}
	}
	return "", text
}

// A semicolon or pipe can introduce a second explicit category on one line.
func inlineSkillGroups(line string) []string {
	var groups []string
	for _, part := range splitOutsideParentheses(line, ";|") {
		label, _ := skillLabel(part)
		if len(groups) == 0 || label != "" {
			groups = append(groups, part)
		} else {
			groups[len(groups)-1] += ", " + part
		}
	}
	if len(groups) <= 1 {
		return []string{line}
	}
	return groups
}

// A standalone category label qualifies all its following rows up to the
// next category or section. Join these before exporting and sourcing them.
func joinSkillRows(lines []ResumeLine) []ResumeLine {
	var expanded []ResumeLine
	for _, line := range lines {
		if line.Kind == "skillGroup" && strings.ContainsAny(line.Text, ";|") {
			for _, group := range inlineSkillGroups(line.Text) {
				expanded = append(expanded, ResumeLine{"skillGroup", group})
			}
		} else {
			expanded = append(expanded, line)
		}
	}
	lines = expanded
	out := make([]ResumeLine, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line.Kind == "skillGroup" {
			label, items := skillLabel(line.Text)
			if label != "" && items == "" {
				var body []string
				for j := i + 1; j < len(lines) && lines[j].Kind == "skillGroup"; j++ {
					next, values := skillLabel(lines[j].Text)
					if next != "" {
						break
					}
					body = append(body, values)
					i = j
				}
				if len(body) > 0 {
					line.Text = label + ": " + strings.Join(body, ", ")
				}
			}
		}
		out = append(out, line)
	}
	return out
}

func splitOutsideParentheses(s, separators string) []string {
	var out []string
	depth := 0 // commas inside parentheses belong to one item: "runtimes (a, b)"
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		return depth == 0 && strings.ContainsRune(separators, r)
	}) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// PDF text selection often keeps visual line breaks inside a single list item.
// A typographic list mark can touch its first word. ASCII hyphens and asterisks
// need a following space so literal text such as "--flag" is preserved.
func sourceBullet(s string) (string, bool) {
	r, n := utf8.DecodeRuneInString(s)
	switch r {
	case '•', '▪', '◦', '●':
	case '-', '*':
		next, _ := utf8.DecodeRuneInString(s[n:])
		if !unicode.IsSpace(next) {
			return "", false
		}
	default:
		return "", false
	}
	body := strings.TrimSpace(s[n:])
	return body, body != ""
}

func wrapConnector(word string) bool {
	switch strings.ToLower(word) {
	case "a", "an", "the", "and", "or", "so", "that", "which", "with", "without", "through", "from", "into", "across", "during", "including", "using", "for", "to", "of", "by", "at", "in", "on", "up", "no", "not":
		return true
	}
	return false
}

func bulletContinuation(prev, line string, hanging bool) bool {
	first, _ := utf8.DecodeRuneInString(line)
	prev = strings.TrimSpace(prev)
	last, _ := utf8.DecodeLastRuneInString(prev)
	if strings.ContainsRune(".!?。！？", last) || prev == "" {
		return false
	}
	words := strings.Fields(prev)
	firstWord, _, _ := strings.Cut(line, " ")
	// Hanging indentation is a structural cue. For flush-left PDF text,
	// require continuing syntax or a sentence fragment after a long line.
	return hanging || last == '\u00ad' || ((last == '-' || last == ',') && unicode.IsLower(first)) ||
		wrapConnector(words[len(words)-1]) || (unicode.IsLower(first) && (wrapConnector(firstWord) || utf8.RuneCountInString(prev) >= 55))
}

func joinBulletText(before, after string) string {
	before = strings.TrimRightFunc(before, unicode.IsSpace)
	switch {
	case strings.HasSuffix(before, "\u00ad"):
		return strings.TrimSuffix(before, "\u00ad") + after
	case strings.HasSuffix(before, "-"):
		r, _ := utf8.DecodeLastRuneInString(strings.TrimSuffix(before, "-"))
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return before + after
		}
	}
	return before + " " + after
}

// Boundaries take precedence over indentation. PDF selection commonly drops
// blank lines between entries. Profile entries excluded from publication also
// provide boundaries, so their text cannot be joined to a published claim.
func resumeFieldBoundary(lines []string, i int, p Profile, previous string, hanging bool) bool {
	line := strings.TrimSpace(lines[i])
	if strings.Contains(line, " | ") || educationDate(line) || isResumeContactLine(line) {
		return true
	}
	for _, entries := range [][]ProfileEntry{p.Experience, p.Projects, p.Education} {
		for _, e := range entries {
			if strings.EqualFold(line, e.Title) || strings.EqualFold(line, e.Org) {
				return true
			}
		}
	}
	last, _ := utf8.DecodeLastRuneInString(line)
	if strings.ContainsRune(".!?。！？", last) {
		return false
	}
	// A title or employer can precede dates, metadata or the next bullet.
	if i+1 < len(lines) {
		next := strings.TrimSpace(lines[i+1])
		if educationDate(next) || strings.Contains(next, " | ") || (next != "" && isResumeContactLine(next)) {
			return true
		}
		if _, bullet := sourceBullet(next); bullet || next == "" {
			first, _ := utf8.DecodeRuneInString(line)
			// A bare caption before another item is ambiguous. A lower-case
			// continuation after a long PDF line can still be a bullet without a period.
			return !unicode.IsLower(first) || (!hanging && utf8.RuneCountInString(previous) < 55 && !strings.HasSuffix(previous, "\u00ad"))
		}
		if i+2 < len(lines) && next != "" && educationDate(strings.TrimSpace(lines[i+2])) {
			return true
		}
	}
	return false
}

// In Profile accomplishment fields unmarked rows remain independent notes.
// In a whole résumé, only marked bullets within work, projects and education
// can take a continuation. All other physical lines retain their structure.
func resumeSourceLines(text string, p Profile, pointsOnly bool) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	inPoints := pointsOnly
	bulletIndent := -1
	var physical string
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		prefix := raw[:len(raw)-len(strings.TrimLeftFunc(raw, unicode.IsSpace))]
		indent := len(prefix)
		if body, marked := sourceBullet(line); marked {
			out = append(out, prefix+"- "+body)
			bulletIndent = indent
			physical = body
			continue
		}
		heading := strings.ToUpper(strings.TrimSuffix(line, ":"))
		unknownHeading := isHeading(line) && !wellKnownAcronyms[line]
		// An uppercase employer or school before a date is still inside its section.
		if unknownHeading && inPoints && i+1 < len(lines) && educationDate(strings.TrimSpace(lines[i+1])) {
			unknownHeading = false
		}
		if !pointsOnly && (standardHeadings[heading] || unknownHeading) {
			section := pipelineSection(heading)
			inPoints = section == "EXPERIENCE" || section == "PROJECTS" || section == "EDUCATION"
		} else if inPoints && bulletIndent >= 0 && line != "" && bulletContinuation(physical, line, indent > bulletIndent) && (pointsOnly || !resumeFieldBoundary(lines, i, p, physical, indent > bulletIndent)) {
			out[len(out)-1] = joinBulletText(out[len(out)-1], line)
			physical = line
			continue
		}
		bulletIndent = -1
		out = append(out, raw)
	}
	return out
}

func achievementLines(text string) []string {
	var points []string
	for _, line := range resumeSourceLines(text, Profile{}, true) {
		t := strings.TrimSpace(line)
		if body, ok := sourceBullet(t); ok {
			t = body
		}
		if t != "" {
			points = append(points, t)
		}
	}
	return points
}

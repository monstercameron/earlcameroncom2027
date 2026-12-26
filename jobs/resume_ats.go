//go:build !js || !wasm

package jobs

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ATSRules are the core editorial and accuracy guardrails shown in the Résumé Studio and MCP kit.
var ATSRules = []string{
	"Use only candidate facts supported by the profile and permitted by its accuracy notes. Keep entries excluded from the résumé off it.",
	"Review required qualifications first, then preferred ones. Where accurate, use the posting's terminology in a specific experience or project bullet.",
	"If a familiar abbreviation differs from the posting, include both the full term and abbreviation once when accurate and readable.",
	"Keep the exported résumé selectable and single-column. Use standard headings (SUMMARY, EXPERIENCE, SKILLS, PROJECTS), consistent dates, and contact info in the body.",
	"Use specific months and years when known. Never guess a month, duration, outcome, or metric.",
	"Use concise action-led bullets (under ~230 chars), avoid first-person pronouns, and target 1–2 pages.",
	"Include education only when the profile permits it. Never add X or Twitter.",
	"Export a text-based PDF, DOCX, or TXT and verify reading order.",
}

// ResumeFormat describes the plain-text layout accepted by the PDF/DOCX renderer.
const ResumeFormat = `Plain text, one item per line:
line 1: your name
line 2: headline (title and focus)
line 3: contact details separated by " | " (location | email | phone | website | GitHub | LinkedIn)
section headings on their own line in capitals: SUMMARY, EXPERIENCE, SKILLS, PROJECTS
role lines: "Title, Company (Team) | Mon YYYY – Mon YYYY" or "– Present"
bullets: lines starting with "- "
skills: one group per line, "Group: item, item, item"`

var (
	degreeRe       = regexp.MustCompile(`(?i)\bbachelor|\bmaster'?s\s+(degree|of|in)\b|\bassociate'?s?\s+degree|\b(b\.s\.|b\.a\.|m\.s\.|a\.s\.|a\.a\.|ph\.d)|\bmba\b|\bdegree\s+in\b|\bgraduated\b`)
	twitterRe      = regexp.MustCompile(`(?i)\b(x\.com|twitter)\b`)
	figureRe       = regexp.MustCompile(`\$\s?\d[\d,.]*\s?[kKmMbB]?|\d[\d,.]*\s?%|\b\d{1,3}(,\d{3})+\b|\b\d+\.\d+[xX]\b|\b\d+[xX]\b`)
	emailRe        = regexp.MustCompile(`[^\s@|]+@[^\s@|]+\.[a-zA-Z]{2,}`)
	phoneRe        = regexp.MustCompile(`\+[1-9](?:[ .()-]*[0-9]){6,14}\b|\(?\d{3}\)?[ .-]?\d{3}[ .-]?\d{4}`)
	pronounRe      = regexp.MustCompile(`(?i)(^|\s)(i|my|me|i'm|i've)\s`)
	regionRe       = regexp.MustCompile(`(?i)\b(county|metro(politan)?|area|region)\b`)
	acronymRe      = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,5}\b`)
	dutyLead       = regexp.MustCompile(`(?i)^(responsible for|duties included|tasked with|worked on|worked with|participated in|helped with)\b`)
	spacedColumns  = regexp.MustCompile(`\S {3,}\S`)
	yearOnly       = regexp.MustCompile(`^(19|20)\d{2}$`)
	headingRe      = regexp.MustCompile(`^[A-Z][A-Z &/,-]{2,40}$`)
	resumeDateLine = regexp.MustCompile(`(?i)^((?:0?[1-9]|1[0-2])/(?:19|20)\d{2}|(?:19|20)\d{2}/(?:0?[1-9]|1[0-2])|(?:[a-z]{3,9}\.?\s+)?(?:19|20)\d{2}(?:-(?:0[1-9]|1[0-2]))?)(?:\s*(?:[-–—]|to)\s*((?:0?[1-9]|1[0-2])/(?:19|20)\d{2}|(?:19|20)\d{2}/(?:0?[1-9]|1[0-2])|(?:[a-z]{3,9}\.?\s+)?(?:19|20)\d{2}(?:-(?:0[1-9]|1[0-2]))?|present|current|now))?$`)
	resumeOr       = regexp.MustCompile(`(?i)\s+(?:or|and/or)\s+`)
	resumeAnd      = regexp.MustCompile(`(?i)\s+and\s+`)
	unsupportedNeg = regexp.MustCompile(`\b(no (prior |professional |direct )?(experience|knowledge|background|exposure)|never (used|worked)|(?:did|do|does) not use|without using|not (experienced|proficient|familiar)|unfamiliar with|want to learn|hope to learn)\b`)
	clauseBreakRe  = regexp.MustCompile(`(?i)[;!?]\s*|\.\s+|\s+(?:but|whereas|however)\b[, ]*\s*`)
)

var wellKnownAcronyms = map[string]bool{
	"AI": true, "API": true, "SQL": true, "HTML": true, "CSS": true, "REST": true, "JSON": true, "XML": true,
	"HTTP": true, "HTTPS": true, "URL": true, "UI": true, "UX": true, "IT": true, "HR": true, "US": true,
	"USA": true, "PDF": true, "NET": true, "AWS": true, "CI": true, "CD": true, "QA": true, "IDE": true,
	"CEO": true, "CTO": true, "VP": true, "OS": true, "CPU": true, "GPU": true, "PHP": true, "GRPC": true,
	"GCP": true, "SDK": true, "CLI": true, "SSH": true, "TLS": true, "SSL": true, "DNS": true, "TCP": true,
	"UDP": true, "MCP": true, "ATS": true, "WASM": true, "DOM": true, "SQLITE": true, "YAML": true, "CSV": true,
}

var standardHeadings = map[string]bool{
	"SUMMARY": true, "PROFESSIONAL SUMMARY": true, "EXPERIENCE": true, "WORK EXPERIENCE": true,
	"WORK HISTORY": true, "EMPLOYMENT HISTORY": true, "EMPLOYMENT": true,
	"ADDITIONAL EXPERIENCE": true, "RELATED EXPERIENCE": true, "RELEVANT EXPERIENCE": true,
	"PROFESSIONAL EXPERIENCE": true, "SKILLS": true, "TECHNICAL SKILLS": true, "PROJECTS": true,
	"SELECTED PROJECTS": true, "CERTIFICATIONS": true, "AWARDS": true, "VOLUNTEER EXPERIENCE": true,
	"EDUCATION": true, "EDUCATION AND TRAINING": true, "TEACHING": true, "PUBLICATIONS": true,
}

var resumeAliases = [][]string{
	{"Amazon Web Services", "AWS"}, {"Google Cloud Platform", "GCP"},
	{"JavaScript", "JS"}, {"TypeScript", "TS"}, {"Golang", "Go"},
	{"Kubernetes", "K8s"}, {"PostgreSQL", "Postgres"}, {"Node.js", "NodeJS"},
	{"continuous integration", "CI"},
	{"machine learning", "ML"}, {"large language model", "LLM"},
	{"large language models", "LLMs"}, {"natural language processing", "NLP"},
	{"user experience", "UX"}, {"user interface", "UI"},
}

// ResumeLine is a parsed structural line in a plain-text résumé.
type ResumeLine struct {
	Kind string // name, headline, contact, heading, role, bullet, text, blank
	Text string
}

// TermEvidence links a matched skill term to the exact résumé or profile line.
type TermEvidence struct {
	Term string `json:"term"`
	Line string `json:"line"`
}

// RequirementEvidence summarizes coverage of one job requirement.
type RequirementEvidence struct {
	Requirement  string         `json:"requirement"`
	Priority     string         `json:"priority"` // Required or Preferred
	Status       string         `json:"status"`   // exact, alias, profile, partial, review, missing
	Lines        []TermEvidence `json:"evidence,omitempty"`
	ProfileLines []TermEvidence `json:"profileEvidence,omitempty"`
	Unmatched    []string       `json:"unmatchedTerms,omitempty"`
	// Note explains a "review" status in a sentence.
	Note string `json:"note,omitempty"`
	// Count is set for wording such as "two of Go, Rust and C++".
	Count *SkillCount `json:"skillCount,omitempty"`
	// ContextFields names the places that mention the skill without showing it
	// was used, such as "employer" or "link or email".
	ContextFields []string `json:"mentionsOutsideSkillEvidence,omitempty"`
}

// Found reports whether the requirement is covered directly in the résumé.
func (r RequirementEvidence) Found() bool {
	return r.Status == "exact" || r.Status == "alias"
}

// ResumeEvidence holds requirement-by-requirement keyword evidence.
type ResumeEvidence struct {
	Requirements   []RequirementEvidence `json:"requirements"`
	RequiredFound  int                   `json:"requiredFound"`
	RequiredTotal  int                   `json:"requiredTotal"`
	PreferredFound int                   `json:"preferredFound"`
	PreferredTotal int                   `json:"preferredTotal"`
}

// ResumeCheck is the complete ATS audit result (Rose blockers, Amber warnings, Emerald passes).
type ResumeCheck struct {
	OK                 bool           `json:"ok"`
	Errors             []string       `json:"errors"`   // hard blockers (rose)
	Warnings           []string       `json:"warnings"` // soft guidance (amber)
	Passes             []string       `json:"passes"`   // passed rules (emerald)
	Words              int            `json:"words"`
	Pages              int            `json:"pdfPages"`
	MatchedSkills      []string       `json:"matchedJobSkills"`
	MissingInProfile   []string       `json:"missingButInProfile"`
	MissingNotProfile  []string       `json:"missingAndNotInProfile"`
	PreferredMatched   []string       `json:"matchedPreferredSkills"`
	PreferredInProfile []string       `json:"preferredMissingButInProfile"`
	Evidence           ResumeEvidence `json:"evidence"`
}

// ResumeDiffChange represents one changed section/line between base and tailored résumé.
type ResumeDiffChange struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Before string `json:"before"`
	After  string `json:"after"`
}

func isHeading(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= 3 && headingRe.MatchString(s)
}

func isContactLine(s string) bool {
	return emailRe.MatchString(s) || phoneRe.MatchString(s) || strings.Contains(s, " | ")
}

func isWorkHistoryHeading(h string) bool {
	switch h {
	case "EXPERIENCE", "WORK EXPERIENCE", "PROFESSIONAL EXPERIENCE", "WORK HISTORY", "EMPLOYMENT HISTORY", "EMPLOYMENT", "RELEVANT EXPERIENCE", "RELATED EXPERIENCE", "ADDITIONAL EXPERIENCE":
		return true
	}
	return false
}

// ParseResume parses plain-text résumé content into typed structural lines.
func ParseResume(text string) []ResumeLine {
	text = norm.NFC.String(strings.ReplaceAll(text, "\r\n", "\n"))
	var out []ResumeLine
	seenHeading, seenContact := false, false
	head := 0
	for _, raw := range strings.Split(text, "\n") {
		s := strings.TrimSpace(raw)
		upper := strings.ToUpper(strings.TrimSuffix(s, ":"))
		switch {
		case s == "":
			out = append(out, ResumeLine{Kind: "blank"})
		case standardHeadings[upper] || ((seenHeading || seenContact) && isHeading(s) && !wellKnownAcronyms[s]):
			seenHeading = true
			out = append(out, ResumeLine{Kind: "heading", Text: upper})
		case !seenHeading && head == 0:
			head++
			out = append(out, ResumeLine{Kind: "name", Text: s})
		case !seenHeading && isContactLine(s):
			seenContact = true
			head++
			out = append(out, ResumeLine{Kind: "contact", Text: s})
		case !seenHeading:
			head++
			out = append(out, ResumeLine{Kind: "headline", Text: s})
		case strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "• ") || strings.HasPrefix(s, "* "):
			idx := strings.Index(s, " ")
			out = append(out, ResumeLine{Kind: "bullet", Text: strings.TrimSpace(s[idx+1:])})
		case strings.Contains(s, " | "):
			out = append(out, ResumeLine{Kind: "role", Text: s})
		default:
			out = append(out, ResumeLine{Kind: "text", Text: s})
		}
	}
	return out
}

func educationOnResume(p Profile) bool {
	for _, e := range p.Education {
		if e.OnResume {
			return true
		}
	}
	return false
}

func employerAcronym(a string, p Profile) bool {
	for _, e := range p.Experience {
		if strings.Contains(e.Org, a) || strings.Contains(e.Title, a) {
			return true
		}
	}
	return false
}

func roleInProfile(line string, p Profile) bool {
	if len(p.Experience) == 0 {
		return true
	}
	l := strings.ToLower(line)
	for _, e := range p.Experience {
		for _, org := range strings.FieldsFunc(e.Org, func(r rune) bool { return r == ',' || r == '(' || r == ')' }) {
			if o := strings.ToLower(strings.TrimSpace(org)); len(o) >= 3 && strings.Contains(l, o) {
				return true
			}
		}
		if t := strings.ToLower(strings.TrimSpace(e.Title)); len(t) >= 3 && strings.Contains(l, t) {
			return true
		}
	}
	return false
}

func roleDates(line string) []string {
	i := strings.LastIndex(line, "|")
	if i < 0 {
		return nil
	}
	parts := resumeDateLine.FindStringSubmatch(strings.TrimSpace(line[i+1:]))
	if parts == nil {
		return nil
	}
	return parts[1:]
}

func profileCorpus(p Profile) string {
	var b strings.Builder
	for _, k := range []string{"name", "headline", "location", "summary", "target_roles", "accuracy_notes"} {
		b.WriteString(p.Fields[k] + "\n")
	}
	for _, list := range [][]ProfileEntry{p.Experience, p.Skills, p.Projects, p.Education} {
		for _, e := range list {
			fmt.Fprintf(&b, "%s\n%s\n%s\n%s %s\n%s\n%s\n", e.Title, e.Org, e.Place, e.Start, e.End, e.Bullets, dateRange(e.Start, e.End))
		}
	}
	return strings.ToLower(b.String())
}

// CheckResume runs every ATS hard blocker, soft warning, passed rule, and skill evidence check.
func CheckResume(text string, p Profile, required, preferred string) ResumeCheck {
	return CheckResumeWith(text, p, required, preferred, ResumeCheckOptions{})
}

// CheckResumeWith is CheckResume with what else is known about the job: its
// certifications and the years of experience it asks for.
func CheckResumeWith(text string, p Profile, required, preferred string, opts ResumeCheckOptions) ResumeCheck {
	c := ResumeCheck{
		Errors:             []string{},
		Warnings:           []string{},
		Passes:             []string{},
		MatchedSkills:      []string{},
		MissingInProfile:   []string{},
		MissingNotProfile:  []string{},
		PreferredMatched:   []string{},
		PreferredInProfile: []string{},
	}
	errf := func(f string, a ...any) { c.Errors = append(c.Errors, fmt.Sprintf(f, a...)) }
	warnf := func(f string, a ...any) { c.Warnings = append(c.Warnings, fmt.Sprintf(f, a...)) }
	passf := func(f string, a ...any) { c.Passes = append(c.Passes, fmt.Sprintf(f, a...)) }

	c.Words = len(strings.Fields(text))
	if strings.TrimSpace(text) == "" {
		errf("The résumé is empty.")
		return c
	}

	lines := ParseResume(text)
	if opts.AsOf.IsZero() {
		opts.AsOf = time.Now()
	}
	c.Evidence = analyzeResumeOn(text, required, preferred, p, opts.Credentials, reviewDay(opts.AsOf))
	corpus := profileCorpus(p)

	headings := map[string]bool{}
	hasEmail := false
	hasPhone := false
	printedEmail := ""
	section := ""
	dutyWarns := 0
	longBulletWarns := 0
	pronounWarns := 0

	for _, l := range lines {
		switch l.Kind {
		case "name":
			if n := norm.NFC.String(strings.TrimSpace(p.Fields["name"])); n != "" && !strings.EqualFold(l.Text, n) {
				warnf("The printed name differs from the current Profile (%q vs %q).", l.Text, n)
			}
		case "contact":
			if m := emailRe.FindString(l.Text); m != "" {
				hasEmail = true
				printedEmail = m
			}
			if phoneRe.MatchString(l.Text) {
				hasPhone = true
			}
			if loc := strings.TrimSpace(strings.Split(l.Text, "|")[0]); regionRe.MatchString(loc) {
				warnf("The contact line gives a region (%q). Prefer city and state.", loc)
			}
		case "heading":
			section = l.Text
			headings[l.Text] = true
			if isWorkHistoryHeading(l.Text) {
				headings["EXPERIENCE"] = true
			}
			if strings.Contains(l.Text, "EDUCATION") && !educationOnResume(p) {
				errf("Remove the %s section: your Profile keeps education off the résumé.", l.Text)
			} else if !standardHeadings[l.Text] {
				warnf("%q is not a standard heading; ATS parsers expect SUMMARY, EXPERIENCE, SKILLS, or PROJECTS.", l.Text)
			}
		case "bullet":
			if dutyLead.MatchString(l.Text) {
				dutyWarns++
				warnf("Bullet starts with a duty phrase (%q); lead with concrete action and ownership.", clipText(l.Text, 60))
			}
			if len(l.Text) > 230 {
				longBulletWarns++
				warnf("Shorten bullet (%d chars; keep under ~230): %q", len(l.Text), clipText(l.Text, 50))
			}
			if pronounRe.MatchString(" " + l.Text + " ") {
				pronounWarns++
				warnf("Drop first-person pronoun in bullet: %q", clipText(l.Text, 50))
			}
		case "role":
			for _, d := range roleDates(l.Text) {
				if yearOnly.MatchString(strings.TrimSpace(d)) {
					warnf("Role line %q gives a year without a month; include months where your profile supports them.", clipText(l.Text, 75))
					break
				}
			}
			if isWorkHistoryHeading(section) && !roleInProfile(l.Text, p) {
				warnf("Role line %q does not match an employer in your Profile's experience.", clipText(l.Text, 75))
			}
		}
	}

	// Acronyms check
	var shortAcronyms []string
	shortSeen := map[string]bool{}
	for _, l := range lines {
		if l.Kind != "bullet" && l.Kind != "text" {
			continue
		}
		for _, a := range acronymRe.FindAllString(l.Text, -1) {
			if wellKnownAcronyms[a] || employerAcronym(a, p) || shortSeen[a] || strings.Contains(text, "("+a+")") || strings.Contains(text, a+" (") {
				continue
			}
			shortSeen[a] = true
			shortAcronyms = append(shortAcronyms, a)
		}
	}
	if len(shortAcronyms) > 0 && len(shortAcronyms) <= 12 {
		warnf("Consider spelling out once beside the acronym: %s.", strings.Join(shortAcronyms, ", "))
	}

	// Hard accuracy blockers
	if m := degreeRe.FindString(text); m != "" && !educationOnResume(p) {
		errf("Remove %q: your Profile has no education on the résumé, so never claim or imply a degree.", m)
	} else {
		passf("Education & degree accuracy rules satisfied.")
	}
	if m := twitterRe.FindString(text); m != "" {
		errf("Remove %q: never list or link an X/Twitter account.", m)
	} else {
		passf("No forbidden X/Twitter links present.")
	}
	if strings.Contains(text, "\t") || spacedColumns.MatchString(text) {
		warnf("Tabs or wide space columns detected; keep a single-column reading order for ATS parsing.")
	} else {
		passf("Single-column reading order (no tabs or multi-column spacing).")
	}

	if !headings["EXPERIENCE"] {
		errf("Add an EXPERIENCE section heading on its own line.")
	} else {
		passf("Standard EXPERIENCE section heading detected.")
	}
	if !headings["SKILLS"] && !headings["TECHNICAL SKILLS"] {
		warnf("Add a SKILLS section to help recruiters and ATS locate your technologies.")
	} else {
		passf("Dedicated SKILLS section heading detected.")
	}

	if !hasEmail {
		errf("Put your email address on the contact line under your name.")
	} else {
		passf("Working email address present in header contact line.")
		if profEmail := strings.TrimSpace(p.Fields["email"]); profEmail != "" && !strings.EqualFold(profEmail, printedEmail) {
			warnf("Printed email (%s) differs from Profile email (%s).", printedEmail, profEmail)
		}
	}
	if !hasPhone {
		if strings.TrimSpace(p.Fields["phone"]) == "" {
			warnf("No phone number on contact line (also blank in Profile).")
		} else {
			warnf("Contact line omits the phone number stored in Profile.")
		}
	}

	// Page count estimate using our real fpdf renderer
	layout, _ := layoutResumePDF(text, "Résumé", "")
	pages, lastLines := 0, 0
	if layout != nil {
		pages, lastLines = layout.pages, layout.lastPageLines
	}
	c.Pages = pages
	switch {
	case pages > 2:
		warnf("Rendered PDF spans %d pages. Trim older or lower-signal bullets to fit within 2 pages.", pages)
	case pages == 2 && lastLines <= 6:
		warnf("Only %d line(s) spill onto page 2; trim 1–2 bullets for a clean 1-page fit.", lastLines)
	case pages > 0:
		passf("Rendered PDF fits cleanly in %d page(s).", pages)
	}

	// Figures check against profile corpus
	if corpus != "" {
		seenFig := map[string]bool{}
		// "20%" is no support for "up to 20%", nor percent for percentage points.
		claims, rest := percentageClaims(text)
		sources, _ := percentageClaims(corpus)
		for _, claim := range claims {
			key := strings.ToLower(claim.quote)
			if !seenFig[key] && !percentageSupported(claim, sources) {
				warnf("The Profile doesn't support %q with this unit and qualifier.", claim.quote)
			}
			seenFig[key] = true
		}
		for _, f := range figureRe.FindAllString(rest, -1) {
			key := strings.ToLower(strings.TrimSpace(f))
			if seenFig[key] {
				continue
			}
			seenFig[key] = true
			if !strings.Contains(corpus, key) && !strings.Contains(corpus, strings.ReplaceAll(key, ",", "")) {
				warnf("Figure %q was not found in your Profile source notes; verify it is backed up.", f)
			}
		}
	}

	if missing := undrawableRunes(text); missing != "" {
		warnf("The PDF can't draw these characters: %s. Spell them differently, or send the Word file.", missing)
	}
	more := reviewResume(text, p, required, c.Evidence, layout, opts)
	c.Errors = append(c.Errors, more.errors...)
	c.Warnings = append(c.Warnings, more.warnings...)
	c.Passes = append(c.Passes, more.passes...)

	if dutyWarns == 0 && longBulletWarns == 0 && pronounWarns == 0 {
		passf("Bullets are concise, action-led, and free of first-person pronouns.")
	}

	for _, r := range c.Evidence.Requirements {
		if r.Priority == "Preferred" {
			if r.Found() {
				c.PreferredMatched = append(c.PreferredMatched, r.Requirement)
			} else if r.Status == "profile" {
				c.PreferredInProfile = append(c.PreferredInProfile, r.Requirement)
			}
			continue
		}
		switch {
		case r.Found():
			c.MatchedSkills = append(c.MatchedSkills, r.Requirement)
		case r.Status == "profile":
			c.MissingInProfile = append(c.MissingInProfile, r.Requirement)
		default:
			c.MissingNotProfile = append(c.MissingNotProfile, r.Requirement)
		}
	}
	if len(c.MissingInProfile) > 0 {
		warnf("Required skills supported in your Profile but missing from this résumé: %s.", strings.Join(c.MissingInProfile, "; "))
	} else if c.Evidence.RequiredTotal > 0 && c.Evidence.RequiredFound > 0 {
		passf("Matched %d of %d required job skills directly in résumé.", c.Evidence.RequiredFound, c.Evidence.RequiredTotal)
	}

	c.OK = len(c.Errors) == 0
	return c
}

// --- Keyword & Evidence Matching ---

type evidenceLine struct{ text, normalized string }

func normalizeWording(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(norm.NFC.String(s)), " "))
}

// skillWording drops addresses, so github.com/example/react is no React
// experience.
func skillWording(line string) string {
	wording, _ := skillLineParts(line)
	return wording
}

func evidenceLines(text string) []evidenceLine {
	var out []evidenceLine
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, evidenceLine{text: line, normalized: skillWording(line)})
		}
	}
	return out
}

func profileEvidenceLines(p Profile) []evidenceLine {
	parts := []string{p.Fields["headline"], p.Fields["summary"]}
	for _, list := range [][]ProfileEntry{p.Experience, p.Education} {
		for _, e := range list {
			if e.OnResume {
				parts = append(parts, e.Title, strings.Join(achievementLines(e.Bullets), "\n"))
			}
		}
	}
	for _, e := range p.Skills {
		if !e.OnResume {
			continue
		}
		if strings.TrimSpace(e.Bullets) == "" {
			parts = append(parts, e.Title)
			continue
		}
		for _, line := range achievementLines(e.Bullets) {
			parts = append(parts, e.Title+": "+line)
		}
	}
	for _, pr := range p.Projects {
		if pr.OnResume {
			parts = append(parts, achievementLines(pr.Bullets)...)
		}
	}
	return evidenceLines(strings.Join(parts, "\n"))
}

func termRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '+' || r == '#'
}

func containsTerm(text, term string) bool {
	if term == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(term)
	last, _ := utf8.DecodeLastRuneInString(term)
	for from := 0; from <= len(text)-len(term); {
		i := strings.Index(text[from:], term)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(term)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		leftOK := start == 0 || !termRune(first) || !termRune(before)
		rightOK := end == len(text) || !termRune(last) || !termRune(after)
		if leftOK && rightOK {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		from = start + size
	}
	return false
}

func supportsWording(text, term string) bool {
	if !containsTerm(text, term) {
		return false
	}
	for _, clause := range clauseBreakRe.Split(text, -1) {
		if positiveEvidenceClause(clause) && containsTerm(clause, term) {
			return true
		}
	}
	return false
}

func findEvidence(lines []evidenceLine, term string) (TermEvidence, bool) {
	target := normalizeWording(term)
	forms := []string{target}
	for _, group := range resumeAliases {
		for _, name := range group {
			if normalizeWording(name) == target {
				forms = append(forms, group...)
				break
			}
		}
	}
	for _, form := range forms {
		f := normalizeWording(form)
		for _, l := range lines {
			if supportsWording(l.normalized, f) {
				return TermEvidence{Term: form, Line: l.text}, f != target
			}
		}
	}
	return TermEvidence{}, false
}

func splitSkillPhrases(s string) []string {
	var out []string
	depth := 0
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		return depth == 0 && (r == ';' || r == '\n' || r == ',')
	}) {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func skillAlternatives(phrase string) []string {
	parts := resumeOr.Split(phrase, -1)
	if len(parts) == 1 {
		return parts
	}
	var out []string
	for _, part := range parts {
		for _, item := range strings.Split(part, ",") {
			if term := strings.TrimSpace(item); term != "" {
				out = append(out, term)
			}
		}
	}
	return out
}

func matchRequirement(lines []evidenceLine, phrase string) RequirementEvidence {
	return matchRecordedRequirement(lines, phrase, nil, reviewDay(time.Now()))
}

// matchRecordedRequirement also knows the certifications recorded for the job.
// A named credential and an explicit count ("two of Go, Rust, C++") have their
// own rules: preparing for an exam isn't holding it, and one language of two
// isn't enough.
func matchRecordedRequirement(lines []evidenceLine, phrase string, credentials []string, day time.Time) RequirementEvidence {
	if c, ok := namedResumeCredential(phrase, credentials); ok {
		return c.assess(lines, phrase, day)
	}
	if group := namedSkillMinimum(phrase); group != nil {
		return group.compare(lines, phrase, credentials, day)
	}
	if skillCountStart.MatchString(phrase) {
		return RequirementEvidence{Requirement: phrase, Status: "review"}
	}
	best := RequirementEvidence{Requirement: phrase, Status: "missing"}
	if e, alias := findEvidence(lines, phrase); e.Line != "" && len(skillAlternatives(phrase)) == 1 && len(resumeAnd.Split(phrase, -1)) == 1 {
		best.Lines = []TermEvidence{e}
		best.Status = "exact"
		if alias {
			best.Status = "alias"
		}
		return best
	}
	for _, alt := range skillAlternatives(phrase) {
		switch normalizeWording(alt) {
		case "equivalent", "similar", "equivalent experience":
			continue
		}
		r := RequirementEvidence{Requirement: phrase, Status: "exact"}
		for _, term := range resumeAnd.Split(alt, -1) {
			ev, alias := credentialOption(lines, term, credentials, day)
			if ev.Line == "" {
				r.Unmatched = append(r.Unmatched, term)
			} else {
				r.Lines = append(r.Lines, ev)
				if alias {
					r.Status = "alias"
				}
			}
		}
		if len(r.Unmatched) == 0 {
			if r.Status == "exact" {
				return r
			}
			if !best.Found() {
				best = r
			}
		} else if !best.Found() && len(r.Lines) > len(best.Lines) {
			r.Status = "partial"
			best = r
		}
	}
	return best
}

// AnalyzeResume evaluates required and preferred skills against the résumé and
// the profile. Pass the certifications recorded for the job, if any, so a short
// name such as "CKA" is read as a credential.
//
// Only professional text counts as evidence: a skill that appears solely in an
// employer's name, a project's name, a school or a link is reported in
// ContextFields instead.
func AnalyzeResume(resume, required, preferred string, p Profile, credentials ...string) ResumeEvidence {
	return analyzeResumeOn(resume, required, preferred, p, credentials, reviewDay(time.Now()))
}

func analyzeResumeOn(resume, required, preferred string, p Profile, credentials []string, day time.Time) ResumeEvidence {
	passages := resumeSkillEvidence(resume, p, false)
	profLines := profileEvidenceLines(p)
	report := ResumeEvidence{Requirements: []RequirementEvidence{}}
	for _, grp := range []struct{ priority, terms string }{{"Required", required}, {"Preferred", preferred}} {
		seen := map[string]bool{}
		for _, phrase := range recordedSkillPhrases(grp.terms) {
			key := normalizeWording(phrase)
			if seen[key] {
				continue
			}
			seen[key] = true
			r := matchRecordedRequirement(passages.professional, phrase, credentials, day)
			r.Priority = grp.priority
			if !r.Found() {
				needed := []string{phrase}
				if (r.Status == "partial" || r.Count != nil) && len(r.Unmatched) > 0 {
					needed = r.Unmatched
				}
				r.ContextFields = passages.mentionsOnlyIn(needed)
				for _, term := range needed {
					if pe := matchRecordedRequirement(profLines, term, credentials, day); pe.Found() {
						r.ProfileLines = append(r.ProfileLines, pe.Lines...)
						if r.Status == "missing" && (r.Count == nil || len(r.ProfileLines) >= r.Count.Minimum) {
							r.Status = "profile"
						}
					}
				}
			}
			report.Requirements = append(report.Requirements, r)
			if grp.priority == "Required" {
				report.RequiredTotal++
				if r.Found() {
					report.RequiredFound++
				}
			} else {
				report.PreferredTotal++
				if r.Found() {
					report.PreferredFound++
				}
			}
		}
	}
	return report
}

// DiffResume builds a section-grouped diff between base and tailored résumé text.
func DiffResume(base, tailored string) []ResumeDiffChange {
	splitSections := func(s string) ([]string, map[string][]string) {
		var order []string
		sec := map[string][]string{}
		cur := "HEADER"
		order = append(order, cur)
		for _, raw := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			t := strings.TrimSpace(raw)
			if t == "" {
				continue
			}
			up := strings.ToUpper(strings.TrimSuffix(t, ":"))
			if standardHeadings[up] || isHeading(t) {
				cur = up
				if _, ok := sec[cur]; !ok {
					order = append(order, cur)
				}
				continue
			}
			sec[cur] = append(sec[cur], t)
		}
		return order, sec
	}

	baseOrder, baseSec := splitSections(base)
	tailOrder, tailSec := splitSections(tailored)
	seen := map[string]bool{}
	var all []string
	for _, k := range append(baseOrder, tailOrder...) {
		if !seen[k] {
			seen[k] = true
			all = append(all, k)
		}
	}

	var changes []ResumeDiffChange
	idx := 0
	for _, name := range all {
		bText := strings.Join(baseSec[name], "\n")
		tText := strings.Join(tailSec[name], "\n")
		if bText == tText {
			continue
		}
		idx++
		detail := "Section modified"
		if bText == "" {
			detail = "Section added in tailored résumé"
		} else if tText == "" {
			detail = "Section removed from tailored résumé"
		}
		changes = append(changes, ResumeDiffChange{
			ID:     fmt.Sprintf("sec-%d-%s", idx, strings.ToLower(strings.ReplaceAll(name, " ", "-"))),
			Title:  name,
			Detail: detail,
			Before: bText,
			After:  tText,
		})
	}
	return changes
}

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

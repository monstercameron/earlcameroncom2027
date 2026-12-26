//go:build !js || !wasm

package jobs

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// Only assign a numerical wording check to an explicit closed list of names.
// Complex alternatives and experience qualifiers still go to the hiring reader.
var countToken = `(?:[1-9][0-9]?|` + strings.Join(smallNumberWords[1:], "|") + `|all|both)`

var skillCountStart = regexp.MustCompile(`(?i)\b(` + countToken + `)(?: or more)? of\b\s*`)

var skillListDescription = regexp.MustCompile(`(?i)^(?:(?:the|these)\s+)?(?:following\b\s*)?(?:(?:programming |technical )?(?:languages|technologies|tools|platforms|skills|frameworks|databases|systems|options)\s*)?$`)

var nonMinimum = regexp.MustCompile(`(?i)\b(?:at most|up to|fewer than|less than|(?:no|not) (?:more|greater) than|not over|not|exactly|only)\s*$|(?:<=?|≤)\s*$`)

var inclusiveLowerBound = regexp.MustCompile(`(?i)\b(?:no|not) (?:fewer|less) than\s*$`)

var exclusiveLowerBound = regexp.MustCompile(`(?i)\b(?:more than|greater than|over)\s*$|>\s*$`)

var countRange = regexp.MustCompile(`(?i)\b` + countToken + `\s*(?:[-–—]|or|to)\s*$`)

var namedOptionSeparator = regexp.MustCompile(`(?i)\s*,\s*(?:(?:and|or)\s+)?|\s*\n\s*|\s+(?:and|or)\s+`)

var countListHeading = regexp.MustCompile(`(?i)\b` + countToken + `(?: or more)? of\b[^.!?:\n]{0,90}:\s*$`)

type skillMinimum struct {
	minimum int
	options []string
}

type SkillCount struct {
	Minimum int      `json:"minimum"`
	Matched []string `json:"matchedOptions"`
}

func namedSkillMinimum(text string) *skillMinimum {
	m := skillCountStart.FindStringSubmatchIndex(text)
	if m == nil {
		return nil
	}
	prefix := text[:m[0]]
	if countRange.MatchString(prefix) || (nonMinimum.MatchString(prefix) && !inclusiveLowerBound.MatchString(prefix)) {
		return nil
	}
	count := strings.ToLower(text[m[2]:m[3]])
	tail := strings.TrimSpace(text[m[1]:])
	if label, body, colon := strings.Cut(tail, ":"); colon {
		if !skillListDescription.MatchString(strings.TrimSpace(label)) {
			return nil
		}
		tail = strings.TrimSpace(body)
	}
	group := &skillMinimum{}
	seen := map[string]bool{}
	for _, option := range namedOptionSeparator.Split(strings.TrimSuffix(tail, "."), -1) {
		option = strings.TrimSpace(option)
		// Parenthetical aliases refer to the same option (e.g. Go (Golang)).
		if name, alias, ok := strings.Cut(option, " ("); ok && strings.HasSuffix(alias, ")") && skillKey(name) == skillKey(strings.TrimSuffix(alias, ")")) {
			option = name
		}
		option = strings.TrimSuffix(option, ".")
		// Slash-separated languages can represent alternatives; reserve automatic
		// counts for unambiguous names and familiar indivisible skill phrases.
		if left, right, slash := strings.Cut(option, "/"); slash {
			switch {
			case skillKey(left) == skillKey(right):
				option = left
			case strings.EqualFold(option, "CI/CD"), strings.EqualFold(option, "TCP/IP"), strings.EqualFold(option, "C/C++"):
			default:
				return nil
			}
		}
		switch strings.ToLower(option) {
		case "equivalent", "similar", "comparable", "other", "others", "etc":
			return nil
		}
		if !shortOptionName.MatchString(norm.NFC.String(option)) {
			return nil
		}
		key := skillKey(option)
		if !seen[key] {
			group.options = append(group.options, option)
			seen[key] = true
		}
	}
	// Overlapping alternatives need interpretation to avoid crediting the same language twice.
	if len(group.options) == 0 || (seen["c/c++"] && (seen["c"] || seen["c++"])) {
		return nil
	}
	switch count {
	case "all":
		group.minimum = len(group.options)
	case "both":
		group.minimum = 2
	default:
		group.minimum = slices.Index(smallNumberWords, count)
		if group.minimum < 0 {
			group.minimum, _ = strconv.Atoi(count)
		}
		if exclusiveLowerBound.MatchString(prefix) {
			group.minimum++
		}
	}
	return group
}

func (g skillMinimum) compare(lines []evidenceLine, phrase string, credentials []string, day time.Time) RequirementEvidence {
	count := &SkillCount{Minimum: g.minimum, Matched: []string{}}
	r := RequirementEvidence{Requirement: phrase, Status: "missing", Count: count}
	exactMatches := 0
	for _, option := range g.options {
		ev, alias := credentialOption(lines, option, credentials, day)
		if ev.Line == "" && strings.EqualFold(option, "C/C++") {
			for _, language := range []string{"C++", "C"} {
				if ev, alias = findEvidence(lines, language); ev.Line != "" {
					break
				}
			}
		}
		if ev.Line == "" {
			r.Unmatched = append(r.Unmatched, option)
			continue
		}
		if !alias {
			exactMatches++
		}
		count.Matched = append(count.Matched, option)
		r.Lines = append(r.Lines, ev)
	}
	switch {
	case len(count.Matched) >= count.Minimum:
		r.Status = "exact"
		if exactMatches < count.Minimum {
			r.Status = "alias"
		}
		r.Unmatched = nil
	case len(count.Matched) > 0:
		r.Status = "partial"
	}
	return r
}

// Pasting a list can erase nesting. A short tool name at the same level can
// complete an explicit list, while a following requirement remains a sibling.
var shortOptionName = regexp.MustCompile(`^(?:[\pL\pN.][\pL\pN./+#_-]*|[\p{Lu}\pN.][\pL\pN./+#_-]*(?: [\p{Lu}\pN.][\pL\pN./+#_-]*){1,4})[.]?$`)

var independentListItem = regexp.MustCompile(`(?i)\b(?:must|also required|is required|are required|is preferred|are preferred|we require|we prefer)\b`)

func skillKey(text string) string {
	key := normalizeWording(text)
	for _, group := range resumeAliases {
		for _, name := range group {
			if normalizeWording(name) == key {
				return normalizeWording(group[0])
			}
		}
	}
	return key
}

var uncertainDuration = regexp.MustCompile(`(?i)\b(?:up to|less than|fewer than|under|almost|not quite|no more than|at most|nearly|without|do not have|don't have|lacks?|lacking)\s*$`)

func explicitSkillDuration(quotes []string, term string, minimum int) bool {
	term = norm.NFC.String(term)
	terms := []string{term}
	for _, group := range resumeAliases {
		for _, name := range group {
			if strings.EqualFold(name, term) {
				terms = group
				break
			}
		}
	}
	var names []string
	for _, t := range terms {
		names = append(names, regexp.QuoteMeta(t))
	}
	skill := "(?:" + strings.Join(names, "|") + ")"
	number := "([0-9]+(?:\\.[0-9]+)?|" + strings.Join(smallNumberWords, "|") + ")"
	duration := number + `\+?\s*(?:years?|yrs?)\b`
	before := regexp.MustCompile(`(?i)(?:^|[^\pL\pN.+#–—-])` + duration + `\s+(?:of\s+)?(?:(?:professional|hands-on|practical)\s+)?(?:experience\s+)?(?:(?:with|in|using|developing in|working with)\s+)?` + skill + `(?:$|[^\pL\pN+#])`)
	after := regexp.MustCompile(`(?i)(?:^|[^\pL\pN+#])` + skill + `(?:\s+(?:experience\s+)?for\s+|\s*[:(]\s*)` + duration)
	for _, quote := range clauseBreakRe.Split(strings.Join(quotes, "; "), -1) {
		quote = strings.Join(strings.Fields(norm.NFC.String(quote)), " ")
		if !positiveEvidenceClause(quote) {
			continue
		}
		for _, re := range []*regexp.Regexp{before, after} {
			for _, m := range re.FindAllStringSubmatchIndex(quote, -1) {
				n := strings.ToLower(quote[m[2]:m[3]])
				y, err := strconv.ParseFloat(n, 64)
				if err != nil {
					y = float64(slices.Index(smallNumberWords, n))
				}
				if y < float64(minimum) {
					continue
				}
				if !uncertainDuration.MatchString(quote[:m[2]]) {
					return true
				}
			}
		}
	}
	return false
}

// A comma is often a list delimiter, but splitting “React, Vue, or Angular”
// would turn a candidate's choice into three independent requirements.
func recordedSkillPhrases(text string) []string {
	var out []string
	lines := strings.Split(strings.ReplaceAll(text, ";", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		clause := strings.TrimSpace(lines[i])
		if countListHeading.MatchString(clause) {
			for i+1 < len(lines) {
				option, marked := sourceBullet(strings.TrimSpace(lines[i+1]))
				if !marked || independentListItem.MatchString(option) {
					break
				}
				clause += "\n" + option
				i++
			}
		}
		if skillCountStart.MatchString(clause) || resumeOr.MatchString(clause) {
			out = append(out, strings.TrimSpace(clause))
		} else {
			out = append(out, splitSkillPhrases(clause)...)
		}
	}
	return out
}

// A negative claim can apply to a list of tools. Only a new sentence or clear
// clause boundary can establish separate positive evidence on the same line.
func positiveEvidenceClause(clause string) bool {
	clause = normalizeWording(clause)
	return !(strings.HasPrefix(clause, "not ") && !strings.HasPrefix(clause, "not only ")) && !unsupportedNeg.MatchString(clause)
}

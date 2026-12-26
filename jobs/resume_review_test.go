//go:build !js || !wasm

package jobs

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var reviewTestDay = time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

const reviewHeader = "Sam Example\nAnalyst\nDover, DE | sam@example.com | 202-555-0197\nEXPERIENCE\n"

func reviewWarnings(t *testing.T, text string, p Profile, required string, opts ResumeCheckOptions) ResumeCheck {
	t.Helper()
	opts.AsOf = reviewTestDay
	return CheckResumeWith(text, p, required, "", opts)
}

func mentions(list []string, want string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, want) })
}

func TestCalendarBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name            string
		dates           []string
		least, possible int
	}{
		{"gap", []string{"Jan 2020 – Dec 2020", "Feb 2022 – Jan 2023"}, 24, 24},
		{"duplicate", []string{"Jan 2020 – Dec 2020", "01/2020 – 12/2020"}, 12, 12},
		{"touching", []string{"Jan 2020 – Jul 2020", "Jul 2020 – Dec 2020"}, 12, 12},
		{"year precision", []string{"2020 – 2023"}, 26, 48},
		{"one month somewhere in a year", []string{"2020 – 2020"}, 1, 12},
		{"overlapping flexible jobs", []string{"2020 – 2020", "2020 – 2020", "Jun 2020 – Aug 2020"}, 3, 12},
		{"separate years without months", []string{"2020 – 2020", "2022 – 2022"}, 2, 24},
		{"ongoing", []string{"2026/09 — Present"}, 4, 4},
		{"future", []string{"Jan 2027 – Dec 2027", "Nov 2026 – Jan 2027"}, 2, 2},
		{"incomplete or reversed", []string{"2018", "Dec 2022 – Jan 2022", "Spring 2020 – 2023", "13/2023 – 2024"}, 0, 0},
	} {
		if got := calendarFor(tc.dates, reviewTestDay); got.least != tc.least || got.possible != tc.possible {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestReviewChronology(t *testing.T) {
	for _, tc := range []struct{ name, jobs, want string }{
		{"in order", "Lead, Elm | Jan 2022 – Present\nAnalyst, Oak | Jan 2019 – Dec 2021", ""},
		{"handover month", "Lead, Elm | Dec 2021 – Present\nAnalyst, Oak | Jan 2019 – Jan 2022", ""},
		{"years only", "Lead, Elm | 2021 – Present\nAnalyst, Oak | 2019 – 2021", ""},
		{"promotion overlap", "Lead, Elm | Jan 2020 – Present\nAnalyst, Elm | Jan 2019 – Dec 2021", ""},
		{"old job first", "Analyst, Oak | Jan 2019 – Dec 2021\nLead, Elm | Jan 2022 – Present", "newest first"},
		{"overlap", "Lead, Elm | Jan 2021 – Present\nAnalyst, Oak | Jan 2019 – Dec 2021", "overlap by 12 months"},
		{"gap", "Lead, Elm | Jan 2022 – Present\nAnalyst, Oak | Jan 2019 – Dec 2020", "at least 12 months between jobs"},
		{"reversed", "Lead, Elm | Dec 2022 – Jan 2022", "ends before it starts"},
		{"future", "Lead, Elm | Jan 2027 – Present", "starts in the future"},
		{"undated", "Lead, Elm | Present team\nAnalyst, Oak | Jan 2019 – Present", ""},
	} {
		chk := reviewWarnings(t, reviewHeader+tc.jobs+"\n- Built reports.\nSKILLS\nTools: SQL", Profile{}, "", ResumeCheckOptions{})
		words := []string{"newest first:", "overlap by", "between jobs", "ends before", "in the future"}
		if tc.want != "" && !mentions(chk.Warnings, tc.want) {
			t.Errorf("%s: missing %q in %v", tc.name, tc.want, chk.Warnings)
		}
		if tc.want == "" {
			for _, w := range words {
				if mentions(chk.Warnings, w) {
					t.Errorf("%s: unexpected %q in %v", tc.name, w, chk.Warnings)
				}
			}
		}
		if !chk.OK {
			t.Errorf("%s: dates should warn and never block: %v", tc.name, chk.Errors)
		}
	}
	p := jobsProfile()
	chk := reviewWarnings(t, strings.Replace(workResume, "Apr 2022", "Apr 2021", 1), p, "", ResumeCheckOptions{})
	if !mentions(chk.Warnings, "but the Profile says Apr 2022") {
		t.Error(chk.Warnings)
	}
	many := "Lead, Elm | Jan 2022 – Present\n- One task done.\nAnalyst, Oak | Jan 2019 – Dec 2021" + strings.Repeat("\n- Built a report.", 4)
	if chk = reviewWarnings(t, reviewHeader+many, Profile{}, "", ResumeCheckOptions{}); !mentions(chk.Warnings, "Give recent work the most room") {
		t.Error(chk.Warnings)
	}
}

func TestReviewNumbers(t *testing.T) {
	p := Profile{Experience: []ProfileEntry{{Title: "Lead", Org: "Elm", Start: "2022-01", OnResume: true,
		Bullets: "Led six analysts.\nCut wait time by up to 20%.\nMoved 1200 records with Python 3."}}}
	for _, tc := range []struct{ bullet, want string }{
		{"Led 6 analysts.", ""}, {"Moved 1,200 records with Python 3 and OAuth2.", ""}, {"Joined in 2022.", ""},
		{"Cut wait time by up to 20 percent.", ""},
		{"Led 14 analysts.", "numbers from the bullets: 14"},
		{"Cut wait time by 20%.", `20%" with this unit and qualifier`},
	} {
		chk := reviewWarnings(t, reviewHeader+"Lead, Elm | Jan 2022 – Present\n- "+tc.bullet, p, "", ResumeCheckOptions{})
		got := mentions(chk.Warnings, "numbers from the bullets") || mentions(chk.Warnings, "Figure") || mentions(chk.Warnings, "qualifier")
		if tc.want == "" && got || tc.want != "" && !mentions(chk.Warnings, tc.want) {
			t.Errorf("%q: %v", tc.bullet, chk.Warnings)
		}
	}
}

func TestReviewCredentials(t *testing.T) {
	p := Profile{
		Experience: []ProfileEntry{{Section: "experience", Title: "Lead", Org: "Elm", Start: "2022-01", OnResume: true}},
		Skills: []ProfileEntry{{Section: "skill", Title: "Certifications", OnResume: true,
			Bullets: "AWS Certified Solutions Architect – Associate\nCertified Kubernetes Administrator (expired)"}},
	}
	for _, tc := range []struct{ line, err, warning string }{
		{"Certifications: AWS Certified Solutions Architect - Associate", "", ""},
		{"Certifications: AWS Certified Solutions Architect – Professional", "exact title", ""},
		{"Certifications: Certified Scrum Master", `Remove "Certified Scrum Master"`, ""},
		{"Certifications: Certified Kubernetes Administrator", "Don't claim", ""},
		{"Certifications: Certified Kubernetes Administrator (expired)", "", ""},
		{"Certifications: active AWS Certified Solutions Architect – Associate", "", "still valid"},
		{"Tools: coached teams for Certified Scrum Master exams", "", ""},
	} {
		chk := reviewWarnings(t, reviewHeader+"Lead, Elm | Jan 2022 – Present\n- Built reports.\nSKILLS\n"+tc.line, p, "", ResumeCheckOptions{})
		if tc.err == "" && !chk.OK || tc.err != "" && !mentions(chk.Errors, tc.err) {
			t.Errorf("%q: errors %v", tc.line, chk.Errors)
		}
		if tc.warning != "" && !mentions(chk.Warnings, tc.warning) {
			t.Errorf("%q: warnings %v", tc.line, chk.Warnings)
		}
	}
	body := reviewHeader + "Lead, Elm | Jan 2022 – Present\n- Built reports.\nCERTIFICATIONS\n- Certified Scrum Master"
	if chk := reviewWarnings(t, body, p, "", ResumeCheckOptions{}); chk.OK {
		t.Error("an invented credential in its own section passed")
	}
	if chk := reviewWarnings(t, body, Profile{}, "", ResumeCheckOptions{}); !chk.OK {
		t.Error("an empty profile can't disprove anything", chk.Errors)
	}
	// A short name is a credential when the job records it as one.
	body = strings.Replace(body, "Certified Scrum Master", "CKA", 1)
	if chk := reviewWarnings(t, body, p, "", ResumeCheckOptions{Credentials: []string{"CKA"}}); chk.OK {
		t.Error("recorded short name not checked")
	}
}

func TestReviewYears(t *testing.T) {
	p := jobsProfile() // Go since Apr 2022, SQL for 39 months, 131 months in all
	for _, tc := range []struct {
		name, required, bullet string
		opts                   ResumeCheckOptions
		want                   string
		absent                 string
	}{
		{"enough overall", "", "Built Go services.", ResumeCheckOptions{MinimumYears: 5}, "", "of experience. The"},
		{"too few overall", "", "Built Go services.", ResumeCheckOptions{MinimumYears: 15}, "asks for 15 years of experience", ""},
		{"from the posting's words", "", "Built Go services.", ResumeCheckOptions{ExperienceText: "At least 20 years of professional experience"}, "asks for 20 years of experience", ""},
		{"skill covered", "3+ years of SQL", "Wrote SQL.", ResumeCheckOptions{}, "", "years of SQL"},
		{"skill short", "8+ years of experience with Go", "Built Go services.", ResumeCheckOptions{}, "asks for 8 years of Go", ""},
		{"recorded requirement", "", "Built Go services.", ResumeCheckOptions{SkillYears: []SkillYears{{"Go", 8}}}, "asks for 8 years of Go", ""},
		{"claimed on the résumé", "", "Used Go for 9 years.", ResumeCheckOptions{SkillYears: []SkillYears{{"Go", 9}}}, "claims 9 years of Go", ""},
		{"career claim", "", "Brings 30 years of professional experience.", ResumeCheckOptions{}, "says \"30 years of professional experience\"", ""},
	} {
		chk := reviewWarnings(t, strings.Replace(workResume, "Built Go services.", tc.bullet, 1), p, tc.required, tc.opts)
		if tc.want != "" && !mentions(chk.Warnings, tc.want) || tc.absent != "" && mentions(chk.Warnings, tc.absent) {
			t.Errorf("%s: %v", tc.name, chk.Warnings)
		}
	}
	p.Experience[0].Bullets = "Used Go for 9 years."
	chk := reviewWarnings(t, workResume, p, "", ResumeCheckOptions{SkillYears: []SkillYears{{"Go", 9}}})
	if mentions(chk.Warnings, "years of Go") {
		t.Error("the profile says it in words", chk.Warnings)
	}
}

func TestReviewSkillContext(t *testing.T) {
	p := jobsProfile()
	p.Skills = []ProfileEntry{{Title: "Tools", Bullets: "SQL, Go, Redis", OnResume: true}}
	text := strings.Replace(workResume, "Tools: SQL", "Tools: SQL, Redis, COBOL", 1)
	chk := reviewWarnings(t, text, p, "SQL; Redis; Maple", ResumeCheckOptions{})
	for _, want := range []string{"no job or project bullet shows them in use: Redis.", "doesn't show these listed skills: COBOL.", `"Maple" appears only in the employer`} {
		if !mentions(chk.Warnings, want) {
			t.Errorf("missing %q in %v", want, chk.Warnings)
		}
	}
	chk = reviewWarnings(t, workResume, p, "SQL; Go", ResumeCheckOptions{})
	if !mentions(chk.Passes, "shown in a job or project bullet") {
		t.Error(chk.Passes)
	}
}

func TestReviewLinks(t *testing.T) {
	p := Profile{Fields: map[string]string{"github": "github.com/sam-example"}}
	for _, tc := range []struct{ contact, want string }{
		{"github.com/sam-example", ""}, {"https://www.github.com/sam-example/", ""},
		{"github.com/someone-else", "differs from the one in the Profile"},
		{"http://folio.example.com/work", "Use https"},
		{"https://folio.example.com/%Q1", "isn't a working web address"},
		{"linkedin.com/in/yourname", "unfinished link"},
		{"folio.example.com/work.", "punctuation"},
		{"LinkedIn", "without an address"},
	} {
		text := strings.Replace(reviewHeader, "202-555-0197", "202-555-0197 | "+tc.contact, 1) + "Lead, Elm | Jan 2022 – Present\n- Built Node.js tools."
		chk := reviewWarnings(t, text, p, "", ResumeCheckOptions{})
		if tc.want != "" && !mentions(chk.Warnings, tc.want) {
			t.Errorf("%s: %v", tc.contact, chk.Warnings)
		}
		if tc.want == "" && !mentions(chk.Passes, "Web links are complete") {
			t.Errorf("%s: %v", tc.contact, chk.Warnings)
		}
	}
}

func TestReviewDrawnPage(t *testing.T) {
	// Grow a bullet word by word until exactly one word wraps.
	orphan := ""
	for s := "Reconciled"; orphan == "" && len(s) < 400; s += " reports" {
		l, err := layoutResumePDF(reviewHeader+"- "+s, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if last := l.lines[len(l.lines)-1]; len(last.rows) == 2 && len(strings.Fields(last.rows[1])) == 1 {
			orphan = s
		}
	}
	if orphan == "" {
		t.Fatal("no bullet wrapped by one word")
	}
	role := "Lead, Elm | Jan 2022 – Present\n- "
	if chk := reviewWarnings(t, reviewHeader+role+orphan, Profile{}, "", ResumeCheckOptions{}); !mentions(chk.Warnings, "leaves a single word") {
		t.Error(chk.Warnings)
	}
	if chk := reviewWarnings(t, reviewHeader+role+orphan+" weekly", Profile{}, "", ResumeCheckOptions{}); mentions(chk.Warnings, "single word") {
		t.Error("two words on the last line are fine", chk.Warnings)
	}
	buried := "Sam Example\nAnalyst\nsam@example.com\nSUMMARY\n" + strings.Repeat("Analyst who builds careful reports for transport networks. ", 30) + "\nEXPERIENCE\n" + role + "Built reports."
	chk := reviewWarnings(t, buried, Profile{}, "", ResumeCheckOptions{})
	if !mentions(chk.Warnings, "The summary takes") || !mentions(chk.Warnings, "No job or project shows in the top third") {
		t.Error(chk.Warnings)
	}
	if chk = reviewWarnings(t, strings.Replace(reviewHeader, "Sam", "Σam", 1)+role+"Built reports.", Profile{}, "", ResumeCheckOptions{}); !mentions(chk.Warnings, "can't draw these characters: Σ") {
		t.Error(chk.Warnings)
	}
}

// The check draws the page to judge it, so the drawing must match the file.
func TestLayoutMatchesTheExportedFile(t *testing.T) {
	text := reviewHeader + "Lead, Elm | Jan 2022 – Present" + strings.Repeat("\n- Reconciled shipment records across every depot in the region and wrote up the exceptions each week for the team.", 60)
	pdf, pages, last, err := RenderResumePDF(text, "T", "A")
	if err != nil || len(pdf) == 0 || pages < 2 {
		t.Fatal(pages, err)
	}
	l, err := layoutResumePDF(text, "T", "A")
	if err != nil || l.pages != pages || l.lastPageLines != last || l.lines[len(l.lines)-1].page != pages {
		t.Fatal(l.pages, l.lastPageLines, err)
	}
	if _, _, _, err := RenderResumePDF(" ", "", ""); err == nil {
		t.Fatal("drew an empty résumé")
	}
}

func TestResumeTerms(t *testing.T) {
	req, pref, opts := resumeTerms("Two of Go, Java, Rust\nSQL", "", []JobRequirement{
		{Kind: "skill", Name: "Golang", Required: true, Years: 3}, {Kind: "skill", Name: "Docker", Required: true},
		{Kind: "certification", Name: "CKA", Required: true}, {Kind: "skill", Name: "Kafka", Years: 2},
	})
	if req != "Two of Go, Java, Rust\nSQL\nDocker\nCKA" || pref != "Kafka" {
		t.Errorf("%q %q", req, pref)
	}
	if !slices.Equal(opts.Credentials, []string{"CKA"}) || !slices.Equal(opts.SkillYears, []SkillYears{{"Golang", 3}}) {
		t.Errorf("%+v", opts)
	}
}

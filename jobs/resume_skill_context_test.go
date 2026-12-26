//go:build !js || !wasm

package jobs

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const skillContextFixture = `Taylor Rust
Data Engineer
java@example.test | Go, Oklahoma | portfolio.example.test/kubernetes
EXPERIENCE
Data Analyst
Oracle
Jan 2020 - Dec 2023
- Reconciled depot records with SQL.
PROJECTS
Redis Monitor
- Built a command-line tool to flag duplicate records.
EDUCATION
Kafka University
Bachelor of Arts in History
May 2019
SKILLS
Languages: C#, Go`

func TestResumeSkillsRequireProfessionalWording(t *testing.T) {
	p := Profile{Projects: []ProfileEntry{{Title: "Redis Monitor", OnResume: true}}}
	report := AnalyzeResume(skillContextFixture, "Rust; Oracle; Redis; Kubernetes; Kafka; Java; SQL; C#; Go", "", p)
	if report.RequiredFound != 3 {
		t.Errorf("got %d matches; only SQL, C# and Go appear in the work or skills", report.RequiredFound)
	}
	for _, x := range report.Requirements {
		if x.Requirement == "Go" && (len(x.Lines) == 0 || x.Lines[0].Line != "Languages: C#, Go") {
			t.Fatal("used contact location as proof", x)
		}
		if x.Requirement == "Redis" && x.Status != "missing" {
			t.Fatal("project name alone is not product experience", x)
		}
	}
	b, _ := json.Marshal(report)
	for _, personal := range []string{"Taylor Rust", "java@example.test", "portfolio.example.test"} {
		if strings.Contains(string(b), personal) {
			t.Errorf("returned private contact text: %s", personal)
		}
	}
}

func TestSkillContextLabelsAndProfessionalCitations(t *testing.T) {
	p := Profile{Skills: []ProfileEntry{{Title: "Platforms", Bullets: "Redis", OnResume: true}}}
	check := AnalyzeResume(skillContextFixture, "Rust; Oracle; Redis; Kubernetes; Kafka; Java; SQL and Redis", "", p)
	for i, want := range []string{"candidate name", "employer", "project name", "contact details", "school", "contact details", "project name"} {
		item := check.Requirements[i]
		if !slices.Equal(item.ContextFields, []string{want}) {
			t.Fatalf("%s: context %v", item.Requirement, item.ContextFields)
		}
		if item.Requirement == "Redis" && (item.Status != "profile" || len(item.ProfileLines) != 1) {
			t.Fatal(item)
		}
		if item.Requirement == "SQL and Redis" && (item.Status != "partial" || len(item.Lines) != 1 || len(item.ProfileLines) != 1) {
			t.Fatal(item)
		}
	}
	positive := strings.Replace(skillContextFixture, "- Reconciled depot records with SQL.", "- Queried Oracle with SQL and archived duplicate records in Redis.", 1)
	check = AnalyzeResume(positive, "Oracle; Redis; SQL", "", p)
	for _, item := range check.Requirements {
		if !item.Found() || len(item.ContextFields) != 0 || !strings.HasPrefix(item.Lines[0].Line, "Queried Oracle") {
			t.Fatal(item)
		}
	}
}

func TestProfessionalWordingInExcerptsLinksAndCaveats(t *testing.T) {
	for _, tc := range []struct{ body, term, want string }{
		{"Used SQL; no experience with Rust or Redis.", "SQL", "exact"},
		{"Used SQL; no experience with Rust or Redis.", "Redis", "missing"},
		{"No prior experience with Rust. Shipped C# services.", "C#", "exact"},
		{"Built Go services, but not Rust libraries.", "Rust", "missing"},
		{"Built Go services, but not Rust libraries.", "Go", "exact"},
		{"Deployed to Amazon Web Services; never used Oracle.", "AWS", "alias"},
		{"Built tools in ASP.NET/C# and Node.js/Express.", "C#", "exact"},
		{"Built tools in ASP.NET/C# and Node.js/Express.", "Node.js", "exact"},
		{"Built dashboards with Socket.IO.", "Socket.IO", "exact"},
		{"Reviewed the query in portfolio.example.test/kubernetes and fixed the SQL join.", "Kubernetes", "missing"},
		{"Reviewed the query in portfolio.example.test/kubernetes and fixed the SQL join.", "SQL", "exact"},
		{"Read rust.example.test and created SQL fixtures.", "Rust", "missing"},
		{"Hands-on Rust development.", "Rust", "exact"},
	} {
		item := AnalyzeResume(tc.body, tc.term, "", Profile{}).Requirements[0]
		if item.Status != tc.want {
			t.Errorf("%q in %q: %s, want %s", tc.term, tc.body, item.Status, tc.want)
		}
	}
}

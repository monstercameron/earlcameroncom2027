//go:build !js || !wasm

package jobs

import "testing"

func TestMinimumSkillWording(t *testing.T) {
	const languages = "Knowledge of at least two of the following: Go, Golang, C#, Java, Rust."
	for _, tc := range []struct {
		group, body, status string
		count               int
	}{
		{languages, "Built a C# tool.\nSkills: Golang.", "alias", 2},
		{languages, "Go, Golang, Go.", "partial", 1},
		{languages, "Skills: C#, Go.\nNo experience with Rust or Java.", "exact", 2},
		{languages, "Used JavaScript.", "missing", 0},
		{"At least 2 of Go/Golang, Java, or Rust", "Built a Java service in a Go environment.", "exact", 2},
		{"Both of the following: Node.js, C++.", "Used Node.js and C#.", "partial", 1},
		{"All of Go, C# and SQL", "Used Go and SQL.", "partial", 2},
		{"More than two of Go, Java, Rust.", "Used Go and Java.", "partial", 2},
		{"No fewer than two of Go, Java, Rust.", "Used Go and Java.", "exact", 2},
		{"Two or more of these languages: C/C++, Java, Go.", "Built C++ code and C libraries.", "partial", 1},
		{"Two of the following languages: C/C++, Java, Go.", "Built C++ and Go tools.", "exact", 2},
		{"Two of the following: C++, Go (Golang), Rust.", "Used Golang and C++.", "alias", 2},
		{"At least two of the following: AWS, Amazon Web Services, Go.", "Used AWS and Amazon Web Services.", "partial", 1},
	} {
		ev := matchRequirement(evidenceLines(tc.body), tc.group)
		if ev.Count == nil || ev.Status != tc.status || ev.Count.Minimum < 2 || len(ev.Count.Matched) != tc.count || len(ev.Lines) != tc.count {
			t.Errorf("%q in %q: %+v", tc.group, tc.body, ev)
		}
	}
	for _, text := range []string{
		"Up to two of these languages: Go, Java, Rust.",
		"Not more than two of the following: Go, Java, Rust.",
		"One or two of the following: Go, Java, Rust.",
		"2–3 of these languages: Go, Java, Rust.",
		"Two of the following: two years of Go, three years of Java.",
		"At least two of: Go, Java, or equivalent.",
		"Knowledge of two of: Go, C/C++, C++.",
		"At least two of: Rust, C#, or another language.",
	} {
		if got := matchRequirement(evidenceLines("Built Go, C++ and Java applications."), text); got.Count != nil || got.Found() {
			t.Errorf("wording check should defer on %q: %+v", text, got)
		}
	}
}

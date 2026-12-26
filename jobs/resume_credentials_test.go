//go:build !js || !wasm

package jobs

import (
	"testing"
	"time"
)

func TestCertificationCoverage(t *testing.T) {
	const term = "AWS Certified Solutions Architect – Associate"
	day, _ := time.Parse(time.DateOnly, "2026-12-03")
	for _, tc := range []struct {
		wording       string
		held, current bool
	}{
		{"Preparing for the " + term + " exam.", false, false},
		{"Professional development: " + term + " exam scheduled.", false, false},
		{"Trained colleagues for the " + term + " exam.", false, false},
		{"Our instructor holds the " + term + " certification.", false, false},
		{"Organizational credentials: " + term, false, false},
		{term + " (expired).", false, false},
		{term + "; expired in August.", false, false},
		{term + ". It expired last August.", false, false},
		{"Certifications: " + term + " (in progress)", false, false},
		{"No " + term + " credential.", false, false},
		{"Earned the " + term + " credential.", true, false},
		{"Certifications: " + term, true, false},
		{"Certifications: " + term + ", Certified Kubernetes Administrator", true, false},
		{"Certifications: " + term + ", pending renewal", false, false},
		{"I currently hold an active " + term + " credential.", true, true},
		{term + " | active", true, true},
		{"Certifications: AWS Certified Solutions Architect - Associate (valid through 2026-12-03)", true, true},
		{term + "; expires on December 4, 2026", true, true},
		{term + " (expires on 2026-12-02)", false, false},
		{term + " (expires December 2027)", true, true},
		{term + " (expires 2026)", false, false},
		{term + " (valid through an undisclosed date)", false, false},
		{"Earned an industry certificate. Studying for " + term + ".", false, false},
	} {
		for _, current := range []bool{false, true} {
			phrase, want := term, tc.held
			if current {
				phrase, want = "Must hold a current "+term+" certification.", tc.current
			}
			review := matchRecordedRequirement(evidenceLines(tc.wording), phrase, nil, day)
			if review.Found() != want || len(review.Lines) != 1 || review.Lines[0].Line != tc.wording || (!want && review.Note == "") {
				t.Errorf("%q/current=%t: %+v (want %t)", tc.wording, current, review, want)
			}
		}
	}
	for _, phrase := range []string{"AWS certification or equivalent cloud experience", "Willing to obtain AWS Certified Solutions Architect within six months", "Experience coaching AWS Certified Solutions Architect candidates", "Industry certification preferred", "Experience with AWS Certificate Manager", "Work with an AWS Certified Solutions Architect"} {
		if c, ok := namedResumeCredential(phrase, nil); ok {
			t.Errorf("routed broader criterion %q to single credential %q", phrase, c.Name)
		}
	}
}

//go:build !js || !wasm

package jobs

import "testing"

func TestGroundedPercentageClaims(t *testing.T) {
	for _, tc := range []struct {
		claim, source string
		supported     bool
	}{
		{"Cut wait time by 20%.", "Cut wait time by up to 20%.", false},
		{"Cut wait time by at most 20%.", "Cut wait time by up to 20 percent.", true},
		{"Cut wait time by 20 percentage points.", "Cut wait time by 20 percent.", false},
		{"Cut error rate by 20 percent.", "Cut error rate by 20 percentage points.", false},
		{"Cut error rate by five percentage points.", "Cut error rate by 5 percentage points.", true},
		{"Cut error rate by five percentage points.", "Cut error rate by 5 percent.", false},
		{"Cut wait time by 20%.", "Cut wait time by 10–20%.", false},
		{"Cut wait time by 10–20%.", "Cut wait time by between 10 and 20 percent.", true},
		{"Cut wait time by 10–20%.", "Cut wait time by 10%. Another pilot cut wait time by 20%.", false},
		{"Cut wait time by at least 20%.", "Cut wait time by more than 20%.", true},
		{"Cut wait time by over 20%.", "Cut wait time by at least 20%.", false},
		{"Cut wait time by 20 percent.", "Cut wait time by approximately 20%.", false},
		{"Cut wait time by roughly 20%.", "Cut wait time by about 20 percent.", true},
		{"Raised reliability by 20%.", "Raised reliability from 10% to 20%.", false},
		{"Raised reliability to 20%.", "Raised reliability from 10% to 20%.", true},
		{"Raised reliability from 10% to 20%.", "Raised reliability from 10 percent to 20 percent.", true},
		{"Recorded a 20% improvement.", "Raised scan reliability to 20%.", false},
		{"Improved by 20 basis points.", "Improved by 20 percentage points.", false},
		{"Improved by 20 basis points.", "Improved by twenty basis points.", true},
		{"Improved by 5%.", "Improved by one hundred and five percent.", false},
		{"Improved by 5%.", "Improved by point five percent.", false},
		{"Improved by 2%.", "Improved by 1/2%.", false},
		{"Improved by half a percent.", "Improved by 20 percent.", false},
		{"Improved by 5%.", "Improved by one point five percent.", false},
		{"Cut wait time by 10–20%.", "Cut wait time by 10 -20 percent.", true},
		{"Cut wait time by 10–20%.", "Cut wait time by 10\nand 20 percent.", false},
		{"Reported +10% growth.", "Reported -10% growth.", false},
		{"Improved by 20 bps.", "Improved by 20 percent.", false},
		{"Improved by 20bps.", "Improved by twenty basis points.", true},
		{"Improved by 5 pp.", "Improved by five percentage points.", true},
		{"Improved by 5 percentage points.", "Improved by 5%.", false},
		{"Observed 20%.", "Observed negative 20 percent.", false},
		{"Observed -20%.", "Observed negative 20 percent.", true},
		{"Observed 20%.", "Observed as high as 20 percent.", false},
		{"Used OAuth 2 and C++20.", "Used C++20 and OAuth 2.", true},
		{"Processed 20 deliveries.", "Raised delivery speed by 20 percent.", false},
		{"Cut wait time by 20%.", "Cut wait time by 20 percent.", true},
	} {
		claims, rest := percentageClaims(tc.claim)
		sources, _ := percentageClaims(tc.source)
		got := true
		for _, c := range claims {
			got = got && percentageSupported(c, sources)
		}
		if tc.claim == "Processed 20 deliveries." {
			// A plain count isn't a percentage; it is left for the other checks.
			if len(claims) != 0 || rest != tc.claim {
				t.Errorf("read %q as a percentage", tc.claim)
			}
			continue
		}
		if got != tc.supported {
			t.Errorf("claim %q, evidence %q: supported=%v, want %v", tc.claim, tc.source, got, tc.supported)
		}
	}
}

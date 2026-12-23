package ui

import "testing"

func TestTongue(t *testing.T) {
	for s, want := range map[string]string{
		"The boat is in the harbour and it is ready for you.":                  "en",
		"El barco está en el puerto y no se va hasta que vuelva la marea.":     "es",
		"Le bateau est dans le port et il ne part pas avant la marée.":         "fr",
		"Das Boot ist im Hafen und es fährt nicht ohne die Flut.":              "de",
		"O barco está no porto e não sai até que a maré suba, como você sabe.": "pt",
		"Il battello è nel porto e non parte con il vento che c'è.":            "it",
		"船は港にあります。":                                                            "ja",
		"船在港口。":                                                                "zh",
		"Лодка в порту.":                                                       "ru",
		"Човен у порту, і він її чекає.":                                       "uk",
		"OK":                         "",
		"12 + 3":                     "",
		"Kubernetes Docker Postgres": "",
	} {
		if got := tongue(s); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}

func TestOverheard(t *testing.T) {
	reading := "Herons stand still in shallow water and wait for fish. They fly slowly with their necks folded."
	for _, v := range [][2]string{
		{"herons stand still in shallow", ""},
		{"herons stands still in shallow water", ""}, // one word misheard
		{"herons stand still what about storks", "what about storks"},
		{"stop", "stop"},
		{"stand stil in sha", ""}, // half a word, and one misheard
		{"herons stand no", "no"},
		{"still in shallow water no", "no"},
		{"tell me about herring gulls herons stand still in", ""}, // it had been said before
		{"", ""},
	} {
		if got := overheard(v[0], reading); got != v[1] {
			t.Errorf("%q: %q, want %q", v[0], got, v[1])
		}
	}
}

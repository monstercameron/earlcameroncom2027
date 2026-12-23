package ui

import "testing"

// A change to the preferences leaves what another page changed.
func TestPrefsTake(t *testing.T) {
	was := ChatPrefs{Memory: true, Look: map[string]string{"font": "serif", "sites": "a.org b.org"}}
	now := was.with()
	now.Tone, now.Look["voice"] = "dry", "x"
	now.Look["sites"] = "b.org"
	delete(now.Look, "font")
	p := ChatPrefs{Shut: true, Memory: false, Look: map[string]string{"font": "serif", "size": "big", "sites": "a.org b.org c.org"}}
	p.take(was, now)
	if !p.Shut || p.Memory || p.Tone != "dry" || len(p.Look) != 3 || p.Look["voice"] != "x" || p.Look["size"] != "big" || p.Look["sites"] != "b.org c.org" {
		t.Errorf("%+v", p)
	}
	if was.Look["font"] != "serif" || was.Look["voice"] != "" {
		t.Error("the copy shares its map")
	}
}

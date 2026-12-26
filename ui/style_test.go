package ui

import "testing"

// Every style must build. One with a property css.Decls doesn't know compiles
// and passes vet, then takes the page down when it is first needed.
func TestEveryStyleBuilds(t *testing.T) {
	if len(lazySheets) < 100 {
		t.Fatalf("only %d styles found", len(lazySheets))
	}
	for i, l := range lazySheets {
		func() {
			defer func() {
				if e := recover(); e != nil {
					t.Errorf("style %d of %d: %v", i, len(lazySheets), e)
				}
			}()
			l.Sheet()
		}()
	}
}

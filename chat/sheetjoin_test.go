package chat

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestLineUp(t *testing.T) {
	for _, v := range []struct{ name, was, now, rows, cols string }{
		{"a column and two rows went in", "Food,Price\nEggs,4\nMilk,2\nBread,1\n", "Food,Shop,Price\n,,\n,,\nEggs,Aldi,4\nMilk,Lidl,2\nBread,Aldi,1\n", "0 3 4 5", "0 2"},
		{"and a price changed too", "Food,Price\nEggs,4\nMilk,2\nBread,1\n", "Shop,Food,Price\nAldi,Butter,3\nAldi,Eggs,4\nLidl,Milk,7\nAldi,Bread,1\n", "0 2 3 4", "1 2"},
		{"sorted", "Food,Price\nEggs,4\nMilk,2\nBread,1\n", "Food,Price\nBread,1\nMilk,2\nEggs,4\n", "0 3 2 1", "0 1"},
		{"a row and a column gone", "Food,Shop,Price\nEggs,Aldi,4\nMilk,Lidl,2\nBread,Aldi,1\n", "Food,Price\nEggs,4\nBread,1\n", "0 1 -1 2", "0 -1 1"},
		{"numbers only", "5\n7\n9\n", "7\n7\n9\n", "0 1 2", "0"},
		{"formulas", "a,b\n1,=A2*2\n2,=A3*2\n", "a,b\n,\n1,=A3*2\n2,=A4*2\n", "0 2 3", "0 1"},
		{"written anew in place", "a,b\nx,y\n", "a,b\np,q\n", "0 1", "0 1"},
	} {
		rows, cols := lineUp(Sheets(v.was)[0], Sheets(v.now)[0])
		say := func(l []int) string {
			var out []string
			for _, i := range l {
				out = append(out, itoa(i))
			}
			return strings.Join(out, " ")
		}
		if say(rows) != v.rows || say(cols) != v.cols {
			t.Errorf("%s: %v %v", v.name, rows, cols)
		}
	}
}

func TestJoinSheets(t *testing.T) {
	base := "@@ style B2:B4 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,2,=B3*2\nBread,1,=SUM(B2:B4)\n"
	for _, v := range []struct{ name, mine, theirs, want string }{
		{"a price, and a column and a row",
			"@@ style B2:B4 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,2.5,=B3*2\nBread,1,=SUM(B2:B4)\n",
			"@@ style C2:C5 bold\nFood,Shop,Price,Sum\nEggs,Aldi,4,=C2*2\nMilk,Lidl,2,=C3*2\nTea,Lidl,3,=C4*2\nBread,Aldi,1,=SUM(C2:C5)\n",
			"@@ style C2:C5 bold\nFood,Shop,Price,Sum\nEggs,Aldi,4,=C2*2\nMilk,Lidl,2.5,=C3*2\nTea,Lidl,3,=C4*2\nBread,Aldi,1,=SUM(C2:C5)\n"},
		{"a row on top, and a sort",
			"@@ style B3:B5 bold\nFood,Price,Sum\nTea,3,=B2*2\nEggs,4,=B3*2\nMilk,2,=B4*2\nBread,1,=SUM(B3:B5)\n",
			"@@ style B2:B4 bold\nFood,Price,Sum\nBread,1,=SUM(B2:B4)\nEggs,4,=B3*2\nMilk,2,=B4*2\n",
			"@@ style B3:B5 bold\nFood,Price,Sum\nTea,3,=B2*2\nBread,1,=SUM(B3:B5)\nEggs,4,=B4*2\nMilk,2,=B5*2\n"},
		{"both add a row",
			"@@ style B2:B4 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,2,=B3*2\nBread,1,=SUM(B2:B4)\nTea,3\n",
			"@@ style B2:B4 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,2,=B3*2\nBread,1,=SUM(B2:B4)\nRice,5\n",
			"@@ style B2:B4 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,2,=B3*2\nBread,1,=SUM(B2:B4)\nRice,5\nTea,3\n"},
		{"a row that one takes out and the other changes",
			"@@ style B2:B4 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,9,=B3*2\nBread,1,=SUM(B2:B4)\n",
			"@@ style B2 bold\nFood,Price,Sum\nEggs,4,=B2*2\n",
			"@@ style B2 bold\nFood,Price,Sum\nEggs,4,=B2*2\nMilk,9,=B3*2\n"},
	} {
		if got := MergeCanvas("sheet", base, v.mine, v.theirs); got != v.want {
			t.Errorf("%s:\n%s", v.name, got)
		}
	}
	if got := MergeCanvas("sheet", "=== A ===\nx,=B!A2\n=== B ===\n1\n2\n", "=== A ===\nx,=B!A2\ny\n=== B ===\n1\n2\n", "=== A ===\nx,=Bees!A3\n=== Bees ===\n0\n1\n2\n"); got != "=== A ===\nx,=Bees!A3\ny\n\n=== Bees ===\n0\n1\n2\n" {
		t.Error(got)
	}
}

// Whatever two people do to a sheet at once, what each wrote is in it, beside
// what it was written beside.
func TestJoinAnything(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for round := range 400 {
		n, wide := 4+rnd.IntN(8), 2+rnd.IntN(4)
		base := Sheet{Name: "Sheet1"}
		for r := range n {
			row := []string{}
			for c := range wide {
				row = append(row, "r"+itoa(r)+"c"+itoa(c))
			}
			base.Rows = append(base.Rows, row)
		}
		src := SheetText([]Sheet{base})
		wrote := map[string]string{}
		order := rnd.Perm(n * wide)
		play := func(who string, cells []int) string {
			text := src
			do := func(e SheetEdit) {
				out, err := EditSheet(text, e)
				if err != nil {
					t.Fatal(err)
				}
				text = out
			}
			for _, k := range cells { // only a cell or two in a row, so that it can be told
				r, c := k/wide, 1+k%(wide-1)
				old := "r" + itoa(r) + "c" + itoa(c)
				if wrote["row"+itoa(r)] != "" {
					continue
				}
				wrote["row"+itoa(r)] = who
				wrote["r"+itoa(r)+"c0"] = who + old
				do(SheetEdit{Do: "paste", Row: r, Col: c, Cells: [][]string{{who + old}}})
			}
			for range rnd.IntN(3) {
				do(SheetEdit{Do: []string{"rows+", "cols+"}[rnd.IntN(2)], Row: rnd.IntN(n), Col: rnd.IntN(wide)})
			}
			if rnd.IntN(4) == 0 {
				do(SheetEdit{Do: "sort", Col: 0, Value: "down", Row: 0})
			}
			return text
		}
		mine, theirs := play("m", order[:2]), play("t", order[2:4])
		got := Sheets(MergeCanvas("sheet", src, mine, theirs))[0]
		for r := range n {
			name := "r" + itoa(r) + "c0"
			i := slices.IndexFunc(got.Rows, func(l []string) bool { return slices.Contains(l, name) })
			if i < 0 {
				t.Fatalf("round %d: %s is gone\n%s\n%s\n%s\n%s", round, name, src, mine, theirs, SheetText([]Sheet{got}))
			}
			if w := wrote[name]; w != "" && !slices.Contains(got.Rows[i], w) {
				t.Fatalf("round %d: %s isn't beside %s\n%s\n%s\n%s\n%s", round, w, name, src, mine, theirs, SheetText([]Sheet{got}))
			}
		}
		if len(got.Rows) > n+4 {
			t.Fatalf("round %d: too long\n%s", round, SheetText([]Sheet{got}))
		}
	}
}

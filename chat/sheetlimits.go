//go:build !js || !wasm

package chat

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// A formula can ask for more than there is: a grid of a billion cells, a text
// that doubles forty times, a sum that never ends. It also can be one that
// the library trips over. None of that may take the website down with it, so
// each formula is worked out on its own, and gives an error in its own cell.

const (
	mostGrid = 1_200_000  // cells of one range or result
	mostWork = 12_000_000 // cells of all the big ones that a formula makes
	mostText = 32_767     // characters of a cell, as in Excel
	bigGrid  = 100_000
	longAsk  = 3 * time.Second // for one question to the library
)

// calcStop ends a formula; it is the error that its cell shows.
type calcStop string

// room makes sure that a grid isn't too large, before it is made.
func room(h, w int) {
	if h > 0 && w > 0 && (h > mostGrid || w > mostGrid || h*w > mostGrid) {
		panic(calcStop("#CALC!"))
	}
}

// alone works one thing out, and gives an error if it can't be done.
func (k *sheetCalc) alone(fn func() grid) (g grid) {
	deep := k.deep
	k.big = 0
	defer func() {
		if r := recover(); r != nil {
			why, ok := r.(calcStop)
			if !ok {
				why = "#VALUE!"
			}
			k.deep, g = deep, just(badCell(string(why)))
		}
	}()
	return fn()
}

func (k *sheetCalc) late() bool {
	return k.dead || !k.until.IsZero() && time.Now().After(k.until)
}

var errLate = errors.New("chat: that takes too long to work out")

// ask has the library work out a cell. It panics on some odd arguments, and
// never comes back from others: that one is left behind, and the library
// isn't asked again.
func (k *sheetCalc) ask(sheet, cell string, opts ...excelize.Options) (string, error) {
	if k.late() {
		return "#CALC!", errLate
	}
	type answer struct {
		got string
		err error
	}
	out := make(chan answer, 1)
	go func() {
		defer func() {
			if recover() != nil {
				out <- answer{"#VALUE!", errors.New("chat: the library can't work that out")}
			}
		}()
		got, err := k.f.CalcCellValue(sheet, cell, opts...)
		out <- answer{got, err}
	}()
	t := time.NewTimer(longAsk)
	defer t.Stop()
	select {
	case a := <-out:
		if len(a.got) > 4*mostText {
			return "#VALUE!", errors.New("chat: that is too long for a cell")
		}
		return a.got, a.err
	case <-t.C:
		k.dead = true
		return "#CALC!", errLate
	}
}

// slowCalls count up to a number they are given, or make a grid or a text of
// that size. They get no big ones.
var slowCalls = map[string]float64{}

// periods are the arguments that such a function counts up to, where the
// others can be large amounts of money.
var periods = map[string][]int{"DB": {2, 3}, "DDB": {2, 3}, "VDB": {2, 3, 4}, "IPMT": {1, 2}, "PPMT": {1, 2}, "ISPMT": {1, 2}, "CUMIPMT": {1, 3, 4}, "CUMPRINC": {1, 3, 4}}

func init() {
	for most, names := range map[float64]string{
		mostCols: "MUNIT",
		170:      "FACT FACTDOUBLE",
		3999:     "ROMAN",
		mostText: "REPT",
		1e5:      "DB DDB VDB IPMT PPMT ISPMT CUMIPMT CUMPRINC",
		1e6:      "BESSELI BESSELJ BESSELK BESSELY COMBIN COMBINA MULTINOMIAL POISSON POISSON.DIST BINOM.DIST BINOMDIST BINOM.DIST.RANGE BINOM.INV CRITBINOM CHIDIST CHISQ.DIST CHISQ.DIST.RT CHIINV CHISQ.INV CHISQ.INV.RT HYPGEOM.DIST HYPGEOMDIST NEGBINOM.DIST NEGBINOMDIST WORKDAY WORKDAY.INTL PERMUT PERMUTATIONA F.INV F.INV.RT FINV",
		1e15:     "GCD LCM",
	} {
		for _, n := range strings.Fields(names) {
			slowCalls[n] = most
		}
	}
}

// tooMuch tells whether a function that is known to be slow gets a number
// that is too big for it, or one that swells a text gets long ones.
func tooMuch(name string, args []grid) bool {
	if most, ok := slowCalls[name]; ok {
		if l := periods[name]; l != nil {
			var counted []grid
			for _, i := range l {
				if i < len(args) {
					counted = append(counted, args[i])
				}
			}
			args = counted
		} else if name == "REPT" && len(args) > 1 {
			n, _ := args[1].at(0, 0).num()
			if float64(len(args[0].at(0, 0).plain()))*n > 4*mostText {
				return true
			}
			args = args[1:]
		}
		return slices.ContainsFunc(args, func(g grid) bool {
			return slices.ContainsFunc(g, func(r []cellVal) bool {
				return slices.ContainsFunc(r, func(v cellVal) bool { n, _ := v.num(); return n > most || n < -most })
			})
		})
	}
	if name == "SUBSTITUTE" && len(args) > 2 {
		return len(args[0].at(0, 0).plain())*max(1, len(args[2].at(0, 0).plain())) > 1<<24
	}
	return false
}

// swells tells whether a function has to be looked at by tooMuch.
func swells(name string) bool { return slowCalls[name] > 0 }

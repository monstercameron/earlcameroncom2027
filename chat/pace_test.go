package chat

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"
	"testing/iotest"
)

func hum(hz float64, rate, n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(9000 * math.Sin(2*math.Pi*hz*float64(i)/float64(rate)))
	}
	return out
}

// pitch counts how often a sound crosses zero upwards, in a second.
func pitch(s []int16, rate int) float64 {
	n := 0
	for i := 1; i < len(s); i++ {
		if s[i-1] < 0 && s[i] >= 0 {
			n++
		}
	}
	return float64(n) * float64(rate) / float64(len(s))
}

func TestPaced(t *testing.T) {
	const rate = 24000
	for _, speed := range []float64{0.75, 1, 1.25, 1.5, 2} {
		in := bytesOf(hum(220, rate, 2*rate))
		// One byte at a time: samples come in halves.
		b, err := io.ReadAll(Paced(io.NopCloser(iotest.OneByteReader(bytes.NewReader(in))), rate, speed))
		if err != nil || len(b)%2 != 0 {
			t.Fatal(len(b), err)
		}
		s := make([]int16, len(b)/2)
		_ = binary.Read(bytes.NewReader(b), binary.LittleEndian, s)
		if long, want := float64(len(s))/rate, 2/speed; math.Abs(long-want) > 0.1 {
			t.Errorf("at %v it takes %.2f s, not %.2f", speed, long, want)
		}
		if hz := pitch(s[:len(s)*9/10], rate); math.Abs(hz-220) > 6 {
			t.Errorf("at %v 220 Hz became %.0f", speed, hz)
		}
	}
	broken := errors.New("broken")
	r := Paced(io.NopCloser(io.MultiReader(bytes.NewReader(bytesOf(hum(220, rate, rate))), iotest.ErrReader(broken))), rate, 1.5)
	if b, err := io.ReadAll(r); err != broken || len(b) == 0 {
		t.Errorf("%d bytes, then %v", len(b), err)
	}
	if b, err := io.ReadAll(Paced(io.NopCloser(bytes.NewReader(nil)), rate, 2)); err != nil || len(b) != 0 {
		t.Errorf("nothing became %d bytes, %v", len(b), err)
	}
}

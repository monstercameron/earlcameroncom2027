//go:build !js || !wasm

package chat

import (
	"io"
	"math"
)

// paced is speech at another speed and the same pitch: pieces of it laid over
// each other where they match best, further apart or closer together than they
// were (WSOLA). A browser can only do this for a file, not for sound that is
// still being made.
type paced struct {
	src io.ReadCloser
	err error

	speed             float64
	piece, over, seek int // in samples

	odd  []byte // half a sample
	in   []float64
	tail []float64 // of the piece before, to be blended into the next
	drop float64   // how much of in is to go, with its fraction
	out  []byte
	buf  [8192]byte
}

// Paced changes the speed of sound of 16 bits and one channel.
func Paced(src io.ReadCloser, rate int, speed float64) io.ReadCloser {
	if speed = min(max(speed, 0.5), 3); math.Abs(speed-1) < 0.01 || math.IsNaN(speed) {
		return src
	}
	return &paced{src: src, speed: speed, piece: rate * 60 / 1000, over: rate * 10 / 1000, seek: rate * 15 / 1000}
}

func (p *paced) Close() error { return p.src.Close() }

func (p *paced) Read(b []byte) (int, error) {
	for len(p.out) == 0 {
		if p.err != nil {
			return 0, p.err
		}
		n, err := p.src.Read(p.buf[:])
		s := append(p.odd, p.buf[:n]...)
		for ; len(s) > 1; s = s[2:] {
			p.in = append(p.in, float64(int16(uint16(s[0])|uint16(s[1])<<8)))
		}
		p.odd = append([]byte{}, s...)
		if p.err = err; err == io.EOF && len(p.in) > 0 {
			left := len(p.in)
			p.in = append(p.in, make([]float64, p.need())...)
			p.work(left)
			p.put(p.tail)
		} else {
			p.work(math.MaxInt)
		}
	}
	n := copy(b, p.out)
	p.out = p.out[n:]
	return n, nil
}

func (p *paced) need() int {
	return max(p.piece, int(math.Ceil(p.speed*float64(p.piece-p.over)))+1) + p.seek
}

// work lays down as many pieces as there is sound for, until most of it is
// used up.
func (p *paced) work(most int) {
	for len(p.in) >= p.need() && most > 0 {
		at := 0
		if p.tail != nil {
			at = p.match()
			for i, v := range p.tail {
				k := float64(i) / float64(p.over)
				p.tail[i] = v*(1-k) + p.in[at+i]*k
			}
			p.put(p.tail)
		} else {
			p.put(p.in[:p.over])
		}
		end := at + p.piece - p.over
		p.put(p.in[at+p.over : end])
		p.tail = append([]float64{}, p.in[end:end+p.over]...)
		p.drop += p.speed * float64(p.piece-p.over)
		n := int(p.drop)
		p.drop -= float64(n)
		p.in = p.in[n:]
		most -= n
	}
}

// match is where the sound goes on most like the tail.
func (p *paced) match() int {
	best, most := 0, math.Inf(-1)
	for at := range p.seek {
		sum, power := 0.0, 1.0
		for i, v := range p.tail {
			w := p.in[at+i]
			sum += v * w
			power += w * w
		}
		if sum /= math.Sqrt(power); sum > most {
			best, most = at, sum
		}
	}
	return best
}

func (p *paced) put(s []float64) {
	for _, v := range s {
		n := uint16(int16(min(max(v, math.MinInt16), math.MaxInt16)))
		p.out = append(p.out, byte(n), byte(n>>8))
	}
}

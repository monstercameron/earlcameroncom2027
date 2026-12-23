//go:build !js

package ui

import (
	"encoding/binary"
	"testing"

	"github.com/dop251/goja"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/parrot"
)

// The piece of JavaScript beside the microphone loses nothing, whatever the
// microphone's rate.
func TestEarScript(t *testing.T) {
	const say = "Bring oars, rope and the éclairs by 9."
	for _, rate := range []int{8000, 16000, 22050, 44100, 48000, 96000} {
		vm := goja.New()
		var got []byte
		_ = vm.Set("sampleRate", rate)
		_ = vm.Set("pass", func(b goja.ArrayBuffer) { got = append(got, b.Bytes()...) })
		if _, err := vm.RunString(`var K, ended = 0; class AudioWorkletProcessor { constructor() { this.port = { postMessage: d => d === "end" ? ended++ : pass(d) }; } }
			const registerProcessor = (name, k) => { K = k; };` + frameScript("ear", nil) + `;const ear = new K();
			const feed = l => { const f = Float32Array.from(l, v => v / 32768); return ear.process([[f, f]]); };`); err != nil {
			t.Fatal(err)
		}
		feed, _ := goja.AssertFunction(vm.Get("feed"))
		in := parrot.Tones(say, rate)
		for l := in; len(l) > 0; l = l[min(128, len(l)):] {
			if _, err := feed(goja.Undefined(), vm.ToValue(l[:min(128, len(l))])); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := vm.RunString(`ear.port.onmessage(); if (ear.process([[]])) throw "it goes on"; if (ended !== 1) throw "it doesn't say that it has ended"`); err != nil {
			t.Error(rate, err)
		}
		s := make([]int16, len(got)/2)
		for i := range s {
			s[i] = int16(binary.LittleEndian.Uint16(got[2*i:]))
		}
		if want := len(in) * 16000 / rate; len(s) < want-20 || len(s) > want+20 {
			t.Errorf("at %d there are %d samples, not %d", rate, len(s), want)
		}
		e := &parrot.Ear{}
		if e.Put(s); rate >= 16000 && e.Text() != say {
			t.Errorf("at %d it is %q", rate, e.Text())
		}
	}
}

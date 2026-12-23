// Runs beside the microphone, in an AudioWorklet, which only takes
// JavaScript. Makes 16 kHz, 16 bits of what comes in, whatever its rate, and
// passes it on ten times a second.
registerProcessor("ec-ear", class extends AudioWorkletProcessor {
  constructor() {
    super();
    this.step = sampleRate / 16000;
    this.at = 0;
    this.sum = this.count = 0;
    this.last = 0;
    this.out = new Int16Array(1600);
    this.n = 0;
    this.port.onmessage = () => { this.pass(); this.port.postMessage("end"); this.over = true; };
  }
  pass() {
    const b = this.out.slice(0, this.n);
    this.n = 0;
    this.port.postMessage(b.buffer, [b.buffer]);
  }
  put(v) {
    this.out[this.n++] = Math.max(-1, Math.min(1, v)) * 32767;
    if (this.n === this.out.length) this.pass();
  }
  process([input]) {
    const c = input[0];
    if (c) for (let i = 0; i < c.length; i++) {
      let v = 0;
      for (const one of input) v += one[i] / input.length;
      // Each sample out is the mean of those that fall to it, which also keeps
      // most of what is too high for 16 kHz from coming back as noise.
      if (this.step >= 1) {
        this.sum += v; this.count++;
        if (++this.at >= this.step) { this.at -= this.step; this.put(this.sum / this.count); this.sum = this.count = 0; }
      } else {
        for (; this.at < 1; this.at += this.step) this.put(this.last + (v - this.last) * this.at);
        this.at -= 1;
        this.last = v;
      }
    }
    return !this.over;
  }
});

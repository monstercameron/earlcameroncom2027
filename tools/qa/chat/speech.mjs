// The microphone, the loudspeaker and the browser's own speech, as the tests of
// speech need them: put into a page before it starts. window.sing(words) is
// heard by the microphone, and window.played is what the loudspeaker was given.
export const fakes = () => {
  // the browser's own
  window.ears = []; window.spoken = [];
  class Ear {
    start() { this.on = true; this.finals = []; window.ears.push(this); }
    stop() { if (this.on) { this.on = false; setTimeout(() => this.onend?.({}), 30); } }
    abort() { this.on = false; }
  }
  if (!window.name.includes("bare")) window.SpeechRecognition = window.webkitSpeechRecognition = Ear; else delete window.webkitSpeechRecognition;
  window.ear = () => window.ears.filter(e => e.on).at(-1);
  window.say = s => { const e = window.ear(); if (!e) return false; e.finals.push(s); e.onresult({ results: e.finals.map(x => Object.assign([{ transcript: x }], { isFinal: true })) }); return true; };
  Object.defineProperty(window, "SpeechSynthesisUtterance", { value: class { constructor(t) { this.text = t; } } });
  Object.defineProperty(window, "speechSynthesis", { value: { getVoices: () => [{ voiceURI: "ada", name: "Ada", lang: "en-GB", localService: true }, { voiceURI: "nel", name: "Nel", lang: "nl-NL", localService: true }], addEventListener() {}, removeEventListener() {},
    speak(u) { window.spoken.push(u.text); setTimeout(() => u.onend?.({}), 60); }, cancel() {} } });
  // the wire
  const connect = AudioNode.prototype.connect, start = AudioBufferSourceNode.prototype.start;
  let wire;
  const mic = () => { if (!wire) { const c = new AudioContext(); wire = { c, out: c.createMediaStreamDestination(), at: 0 }; } return wire; };
  window.mics = 0; window.played = [];
  const real = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
  navigator.mediaDevices.getUserMedia = async o => {
    if (!o.audio) return real(o);
    await new Promise(r => setTimeout(r, window.asks || 0)); window.mics++; const s = mic().out.stream.clone(), t = s.getAudioTracks()[0], stop = t.stop.bind(t);
    let on = true; t.stop = () => { if (on) { on = false; window.mics--; } stop(); }; return s;
  };
  // answers of the server that get lost, and which ear it is
  const ask = window.fetch.bind(window); window.lose = 0;
  window.fetch = async (u, o) => { const s = String(u); if (/speech\/hear/.test(s) && !/drop/.test(s)) { window.earId = new URL(s, location.href).searchParams.get("id"); const r = await ask(u, o); if (window.lose > 0 && o.body?.length !== 0) { window.lose--; throw new TypeError("Failed to fetch"); } return r; } return ask(u, o); };
  AudioBufferSourceNode.prototype.start = function (at = 0, ...a) {
    if (this.context !== wire?.c) {
      window.played.push([at, this.buffer.duration, this.context.currentTime]);
      if (window.echo) { // the microphone hears the loudspeaker, a little later
        const { c, out } = mic(), x = c.createBufferSource(); x.buffer = this.buffer; connect.call(x, out);
        window.lag ??= c.currentTime - this.context.currentTime + 0.1; start.call(x, at + window.lag);
      }
    }
    return start.call(this, at, ...a);
  };
  window.sing = (s, after = 0) => { // s is heard by the microphone
    const { c, out } = mic(), rate = 48000, n = rate * 0.05, bytes = new TextEncoder().encode(s), b = c.createBuffer(1, bytes.length * 2 * n, rate), d = b.getChannelData(0);
    bytes.forEach((v, i) => [v >> 4, v & 15].forEach((half, j) => { const f = 500 + 100 * (half + 16 * j); for (let k = 0; k < n; k++) d[(i * 2 + j) * n + k] = 0.3 * Math.sin(2 * Math.PI * f * k / rate); }));
    const x = c.createBufferSource(); x.buffer = b; connect.call(x, out); const at = Math.max(c.currentTime + 0.05, wire.at) + after; start.call(x, at); wire.at = at + b.duration; return (wire.at - c.currentTime) * 1000;
  };
};

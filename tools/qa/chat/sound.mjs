// Speech, the camera and the screen, with a recogniser and voices that do as
// the test says: dictation that goes on, notes from talk, a recording
// written down, interpreting, and interrupting while Glimmer speaks.
import { ok, open, click, has, text, axe, fits, finish, until, wait, phone, base, box, browser, idle } from "./lib.mjs";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const fakes = () => {
  window.ecSpeechTrack = true; window.ears = []; window.spoken = [];
  class Ear {
    start(track) { this.on = true; this.track = track; this.finals = []; window.ears.push(this); }
    stop() { if (this.on) { this.on = false; setTimeout(() => this.onend?.({}), 30); } }
    abort() { this.on = false; }
  }
  window.SpeechRecognition = window.webkitSpeechRecognition = Ear;
  window.ear = () => window.ears.filter(e => e.on).at(-1);
  window.say = (s, final = true) => { const e = window.ear(); if (!e) return false; const l = [...e.finals, { t: s, f: final }]; if (final) e.finals = l;
    e.onresult({ results: l.map(x => Object.assign([{ transcript: x.t }], { isFinal: x.f })) }); return true; };
  window.sleepy = () => { const e = window.ear(); e.on = false; e.onend({}); };
  const voices = [{ voiceURI: "ada", name: "Ada", lang: "en-GB" }, { voiceURI: "bea", name: "Bea", lang: "es-ES" }, { voiceURI: "eva", name: "Eva", lang: "es-MX" }];
  let queue = [];
  Object.defineProperty(window, "SpeechSynthesisUtterance", { value: class { constructor(t) { this.text = t; } } });
  Object.defineProperty(window, "speechSynthesis", { value: { getVoices: () => voices, addEventListener() {}, removeEventListener() {},
    speak(u) { window.spoken.push([u.text, u.voice?.voiceURI, u.lang]); queue.push(u); const ms = window.slow ? 60000 : 60; setTimeout(() => { if (queue.includes(u)) { queue = queue.filter(x => x !== u); u.onend?.({}); } }, ms); },
    cancel() { const q = queue; queue = []; window.hushed = (window.hushed || 0) + 1; q.forEach(u => u.onerror?.({})); } } });
};
const p = await open("/chat", { before: fakes }), id = Date.now().toString(36), dlg = '[role="dialog"], dialog[open]';
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/sound-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const say = (s, f = true) => p.evaluate((s, f) => window.say(s, f), s, f), listens = () => until(p, () => !!window.ear());
const option = async name => { await click(p, "Options", '[data-ec="composer"]'); await click(p, name); };
const select = async (label, v) => { const e = await p.evaluateHandle(l => [...document.querySelectorAll("select")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim() === l).at(-1), label); if (!e.asElement()) return ok(`a choice “${label}”`, false); await e.asElement().select(v); await wait(500); };

for (let i = 0; i < 20; i++) { const b = await p.evaluate(() => { const b = [...document.querySelectorAll('[data-ec="composer"] button')].find(b => /^Remove /.test(b.ariaLabel || b.innerText)); b?.click(); return !!b; }); if (!b) break; await wait(150); }

// --- this is about the browser's own; voice.mjs is about Glimmer's
const whose = async v => { await go("/chat?view=settings"); if (await p.evaluate(() => !!document.querySelector('[data-ec="own-voice"] select'))) { await select("Who speaks", v); await select("Who listens", v); } await go("/chat"); };
await whose("browser");

// --- dictation goes on after the browser gives up
await click(p, "Dictate"); await listens(); await say("The first part"); await p.evaluate(() => window.sleepy()); await wait(300); await listens(); await say("and the second");
ok("dictation goes on after a silence", await box(p) === "The first part and the second", await box(p));
await say("still changing", false); ok("words show while they are spoken", (await box(p)).endsWith("second still changing"), await box(p));
await click(p, "Stop dictating"); await wait(300); ok("until it is stopped", await has(p, "Dictate") && !await p.evaluate(() => !!window.ear())); 
await p.evaluate(() => { const t = document.querySelector('[data-ec="composer"] textarea'); t.focus(); t.select(); document.execCommand("delete"); });

// --- notes
await option("Take notes from talk"); await listens(); ok("notes are being taken", await sees(/Writing down what is said/)); await say(`We meet again on Friday ${id}`); await say("Ada brings the charts"); await say("and then", false);
ok("the last words show", await sees(/and then/, '[data-ec="notes"]')); await shot("notes"); await axe(p, "taking notes"); await fits(p, "taking notes");
await click(p, "Pause", '[data-ec="notes"]'); ok("they can be paused", await sees(/Paused/, '[data-ec="notes"]'));
await go("/chat"); await option("Take notes from talk"); await listens(); ok("a closed tab loses nothing", await sees(/Ada brings the charts/, '[data-ec="notes"]')); await say("Bring oars");
await click(p, "Make notes"); ok("they become a message", await sees(/Turn this recording into notes/, '[data-ec="turn"]')); await idle(p);
ok("with what was said", await p.evaluate(async () => { const a = [...document.querySelectorAll('[data-ec="turn"] button, [data-ec="turn"] a')].find(x => /Recording/.test(x.innerText)); return !!a; }), await text(p, '[data-ec="turn"]')); await shot("notes-made");
await go("/chat"); await option("Take notes from talk"); await listens(); ok("the next ones begin empty", !(await text(p, '[data-ec="notes"]')).includes("oars")); await click(p, "Throw it away"); ok("and can be thrown away", await until(p, () => !document.querySelector('[data-ec="notes"]')));

// --- talking: interrupting, and other languages
await click(p, "Talk"); await listens(); await p.evaluate(() => { window.slow = true; }); await say("say Herons stand still in the water and wait for fish."); ok("a spoken message goes by itself", await sees(/Herons stand still/, '[data-ec="turn"]')); ok("the reply is read", await until(p, () => window.spoken.some(x => /Herons/.test(x[0]))));
await listens(); await say("herons stand still in the", false); await wait(300); ok("its own voice doesn't stop it", await sees(/Speaking/, '[data-ec="voice"]'));
await say("herons stand still say what about storks", false); ok("someone else's does", await sees(/Listening/, '[data-ec="voice"]') && await sees(/say what about storks/, '[data-ec="voice"]'), await text(p, '[data-ec="voice"]')); await shot("interrupted");
await p.evaluate(() => { window.slow = false; }); ok("and is the next message", await sees(/^what about storks/m, '[data-ec="turn"]')); await until(p, () => /Listening/.test(document.querySelector('[data-ec="voice"]')?.innerText)); await listens();
await say("say El barco está en el puerto y no se va hasta que vuelva la marea."); ok("Spanish is read by a Spanish voice", await until(p, () => window.spoken.some(x => /El barco/.test(x[0]) && x[1] === "bea")), await p.evaluate(() => window.spoken));

// --- showing it something while talking
await until(p, () => /Listening/.test(document.querySelector('[data-ec="voice"]')?.innerText)); await click(p, "Camera", '[data-ec="voice"]'); ok("the camera shows what it sees", await until(p, () => document.querySelector('[data-ec="voice"] video')?.videoWidth > 0)); await axe(p, "talking with the camera on"); await fits(p, "talking"); await shot("camera-talk");
await listens(); await say("say I see it."); ok("a picture goes with the message", await until(p, () => [...document.querySelectorAll('[data-ec="turn"] img')].some(x => /Camera/.test(x.alt) && x.naturalWidth > 100))); await click(p, "End"); await wait(300);
ok("ending turns the camera off", await until(p, () => !document.querySelector('[data-ec="voice"] video')));

// --- the talk goes on while work is done, and its report is read at a pause
await go("/chat"); await click(p, "Talk"); await listens(); await p.evaluate(() => { window.spoken = []; }); await say(`call start_chats {"chats":[{"title":"Tides ${id}","task":"pause 3\\nsay High at noon."}]}`); await sees(/Tides/, '[data-ec="turn"]'); await until(p, () => !/Listening/.test(document.querySelector('[data-ec="voice"]')?.innerText)); ok("a job doesn't hold up the talk", await sees(/Listening/, '[data-ec="voice"]'), await text(p, '[data-ec="voice"]')); await listens();
await say("say Meanwhile the wind is fair."); ok("it can be asked something else", await until(p, () => window.spoken.some(x => /wind is fair/.test(x[0])))); await shot("talk-on");
ok("then the report is read out", await until(p, () => /report/i.test(document.querySelector('[data-ec="thread"]').innerText) && window.spoken.length > 1 && !/wind is fair/.test(window.spoken.at(-1)[0])), await p.evaluate(() => window.spoken)); ok("and it listens again", await sees(/Listening/, '[data-ec="voice"]')); await click(p, "End"); await wait(400);

// --- a photo, and the screen
await go("/chat"); await option("Take a photo…"); ok("the camera opens", await until(p, () => document.querySelector('[data-ec="camera"] video')?.videoWidth > 0)); await axe(p, "the camera"); await shot("photo");
await click(p, "Take the photo"); ok("a photo is attached", await until(p, () => !!document.querySelector('[data-ec="composer"] img') && !document.querySelector('[data-ec="camera"]')));

// --- a recording
const dir = mkdtempSync(join(tmpdir(), "sound-")), rate = 8000, n = rate * 2, wav = Buffer.alloc(44 + n * 2);
wav.write("RIFF", 0); wav.writeUInt32LE(36 + n * 2, 4); wav.write("WAVEfmt ", 8); wav.writeUInt32LE(16, 16); wav.writeUInt16LE(1, 20); wav.writeUInt16LE(1, 22); wav.writeUInt32LE(rate, 24); wav.writeUInt32LE(rate * 2, 28); wav.writeUInt16LE(2, 32); wav.writeUInt16LE(16, 34); wav.write("data", 36); wav.writeUInt32LE(n * 2, 40);
for (let i = 0; i < n; i++) wav.writeInt16LE(Math.round(Math.sin(i / 5) * 8000), 44 + i * 2);
writeFileSync(join(dir, "memo.wav"), wav);
const maker = await browser.newPage(); await maker.goto(base + "/404"); const film = await maker.evaluate(async () => {
  const cv = document.createElement("canvas"); cv.width = 320; cv.height = 180; const x = cv.getContext("2d"), r = new MediaRecorder(cv.captureStream(20)), l = []; r.ondataavailable = e => l.push(e.data); r.start(200);
  for (let i = 0; i < 30; i++) { x.fillStyle = `hsl(${i * 12} 60% 50%)`; x.fillRect(0, 0, 320, 180); await new Promise(f => setTimeout(f, 50)); }
  await new Promise(f => { r.onstop = f; r.stop(); }); const b = new Uint8Array(await new Blob(l).arrayBuffer()); let s = ""; b.forEach(c => s += String.fromCharCode(c)); return btoa(s); });
writeFileSync(join(dir, "clip.webm"), Buffer.from(film, "base64")); await maker.close();
const attach = async f => { const [pick] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), p.evaluate(() => document.querySelector('[data-ec="composer"] input[type="file"]').click())]); await pick.accept([join(dir, f)]); };
await go("/chat"); await attach("memo.wav"); ok("a sound file asks what to do", await sees(/write down what is said/, dlg)); await click(p, "Write down what is said", dlg); await listens();
ok("it listens to the file, not the microphone", await p.evaluate(() => window.ear().track?.kind === "audio")); await say(`tide at nine ${id}`); await axe(p, "writing it down"); await shot("recording");
ok("the words are attached", await until(p, () => /memo, written down/.test(document.querySelector('[data-ec="composer"]').innerText)), await text(p, dlg)); await click(p, "memo, written down.txt", '[data-ec="composer"]'); ok("with their times", await sees(new RegExp(`\\[0:0\\d\\] tide at nine ${id}`), dlg), await text(p, dlg)); await p.keyboard.press("Escape"); await wait(300);
await go("/chat"); await attach("clip.webm"); await click(p, "Take 8 pictures from it", dlg); ok("a film gives pictures", await until(p, () => document.querySelectorAll('[data-ec="composer"] img[alt^="clip"]').length === 8), [await text(p, dlg), await text(p, '[data-ec="composer"]')]); await shot("stills"); await fits(p, "eight pictures");

// --- interpreting
await go("/chat"); await option("Interpret…"); await sees(/One speaks/, dlg); await axe(p, "interpreting"); await click(p, "Speak English", dlg); await listens(); await say("Where is the harbour?"); 
ok("it is said in the other language", await until(p, () => document.querySelectorAll('[data-ec="interpret"] ol li').length === 1), await text(p, dlg)); ok("by a voice for it", await until(p, () => window.spoken.at(-1)?.[1] === "bea"), await p.evaluate(() => window.spoken));
ok("then the other is listened to", await sees(/Listening for Spanish/, dlg)); await say("Está a la izquierda."); ok("and put into English", await until(p, () => document.querySelectorAll('[data-ec="interpret"] ol li').length === 2 && window.spoken.at(-1)?.[1] === "ada")); await shot("interpret"); await fits(p, "interpreting");
await click(p, "Add it to my message", dlg); ok("it can be kept", await until(p, () => /Interpreted/.test(document.querySelector('[data-ec="composer"]').innerText)));

// --- showing how something is done
if (!phone) {
  await go("/chat?view=skills"); await p.evaluate(() => { const c = document.createElement("canvas"), x = c.getContext("2d"); c.width = 640; c.height = 360; let n = 0; const draw = () => { x.fillStyle = ["#234", "#a42", "#2a4", "#aa2"][Math.floor(n++ / 25) % 4]; x.fillRect(0, 0, 640, 360); }; draw(); window.drawing = setInterval(draw, 100); navigator.mediaDevices.getDisplayMedia = async () => c.captureStream(10); });
  await click(p, "Show Glimmer how"); ok("it watches the screen", await sees(/Watching your screen/, '[data-ec="show"]')); await listens(); await say("First I open the harbour log"); await axe(p, "showing how"); await fits(p, "showing how"); await shot("show");
  ok("pictures are taken as it changes", await until(p, () => /[3-9] pictures/.test(document.querySelector('[data-ec="show"]').innerText)), await text(p, '[data-ec="show"]')); await click(p, "Make a skill of it");
  ok("they go to a chat that makes a skill", await sees(/shown you how I do something/, '[data-ec="turn"]') && await until(p, () => /Said\.txt/.test(document.querySelector('[data-ec="turn"]').innerText) && [...document.querySelectorAll('[data-ec="turn"] img')].filter(x => /^Screen /.test(x.alt) && x.naturalWidth === 640).length > 2), (await text(p, '[data-ec="turn"]')).slice(0, 300)); await idle(p); await shot("shown");
}

// --- settings
await go("/chat?view=settings"); await select("A voice for replies in", "es"); await select("Voice for Spanish", "eva"); await go("/chat?view=settings"); await select("A voice for replies in", "es"); ok("a voice for a language is kept", await p.evaluate(() => [...document.querySelectorAll("select")].some(s => s.value === "eva"))); await axe(p, "the voice settings"); await select("Voice for Spanish", "");
await whose("");
await finish();

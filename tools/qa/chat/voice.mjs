// Glimmer's own voice and hearing, with real sound: a stand-in speaks and
// understands tones (tools/qa/parrot), the page's microphone is a wire that
// this test sings into, and what the loudspeaker plays can be led back into
// it. The browser's own recogniser and voices are there too, to see when they
// are used: only where Glimmer's can't be.
import { ok, open, click, has, text, axe, fits, finish, until, wait, phone, base, box, idle } from "./lib.mjs";
import { fakes } from "./speech.mjs";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const bird = process.env.PARROT || "http://127.0.0.1:8799", dlg = '[role="dialog"], dialog[open]';
const mode = (is, slow = "") => fetch(`${bird}/parrot/mode?is=${is}&slow=${slow}`, { method: "POST" });
const said = async () => (await (await fetch(`${bird}/parrot/said`)).json()).said || [], ears = async () => (await (await fetch(`${bird}/parrot/said`)).json()).ears;
const later = async (f, n = 100) => { for (let i = 0; i < n; i++) { if (await f()) return true; await wait(100); } return false; };
await mode("", "0s");

const p = await open("/chat", { before: fakes }), id = Date.now().toString(36);
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/voice-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const sing = async (s, after = 0) => wait(await p.evaluate((s, a) => window.sing(s, a), s, after)), open1 = () => until(p, () => window.mics === 1), shut = () => until(p, () => window.mics === 0);
const select = async (label, v) => { const e = await p.evaluateHandle(l => [...document.querySelectorAll("select")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim() === l).at(-1), label); if (!e.asElement()) return ok(`a choice “${label}”`, false); await e.asElement().select(v); await wait(600); };
const empty = async () => { await p.evaluate(() => { const t = document.querySelector('[data-ec="composer"] textarea'); t.focus(); t.select(); document.execCommand("delete"); }); await wait(200); };
const option = async name => { await click(p, "Options", '[data-ec="composer"]'); await click(p, name); };
const browserUsed = () => p.evaluate(() => [window.ears.length, window.spoken.length].join());
const calm = () => p.evaluate(() => { window.played = []; });
for (let i = 0; i < 20; i++) { const b = await p.evaluate(() => { const b = [...document.querySelectorAll('[data-ec="composer"] button')].find(b => /^Remove /.test(b.ariaLabel || b.innerText)); b?.click(); return !!b; }); if (!b) break; await wait(150); }
await empty();

// --- settings
const ready = async () => { for (let i = 0; i < 40; i++) { await go("/chat?view=settings"); if (await p.evaluate(() => /Glimmer understands English/.test(document.querySelector('[data-ec="own-voice"]')?.innerText))) return true; await wait(1500); } return false; };
ok("the settings say what Glimmer's speech can do", await ready(), await text(p, '[data-ec="own-voice"]'));
await select("Who speaks", ""); await select("Who listens", ""); await select("Glimmer's voice", "serena"); await select("Speed", "");
await p.evaluate(() => { const t = document.querySelector('[name="how-glimmer-should-speak"]'); t.focus(); t.select(); document.execCommand("insertText", false, "calm and warm"); }); await wait(200); await click(p, "Save the way of speaking"); await wait(500);
await axe(p, "the settings of the voice"); await fits(p, "the settings of the voice"); await p.evaluate(() => document.querySelector('[data-ec="own-voice"]').scrollIntoView()); await shot("settings");
let n = (await said()).length; await calm(); await click(p, "Hear it");
ok("the voice can be heard", await later(async () => (await said()).length > n)); let last = (await said()).at(-1); ok("it is the one that was chosen, spoken as asked", last.Voice === "serena" && last.Instructions === "calm and warm" && /how I'll sound/.test(last.Input), last);
ok("it is played", await until(p, () => window.played.reduce((s, x) => s + x[1], 0) > 2)); const normal = await until(p, () => { const l = window.played; return l.length > 3 && l.at(-1)[0] + l.at(-1)[1] - l[0][0] > 2.3; }) && await p.evaluate(() => window.played.reduce((s, x) => s + x[1], 0));
ok("without a gap", await p.evaluate(() => window.played.every((x, i, l) => !i || Math.abs(x[0] - l[i - 1][0] - l[i - 1][1]) < 0.01)), await p.evaluate(() => window.played));
await select("Speed", "2"); await wait(1500); await calm(); await click(p, "Hear it"); await until(p, () => window.played.length > 1); await wait(1500); const quick = await p.evaluate(() => window.played.reduce((s, x) => s + x[1], 0));
ok("twice as fast takes half as long", quick > normal * 0.4 && quick < normal * 0.65, [normal, quick]); await select("Speed", "");

// --- dictation
await go("/chat"); await click(p, "Dictate"); ok("the microphone opens", await open1()); await sing("The first part"); ok("words show as they are said", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "The first part"), await box(p));
await sing(" and the second", 1); ok("and go on after a pause", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "The first part and the second"), await box(p)); await axe(p, "dictating"); await shot("dictate");
await sing("to the last word"); await click(p, "Stop dictating"); ok("the last words aren't lost", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "The first part and the second to the last word"), await box(p));
ok("and the microphone is let go", await shut() && await has(p, "Dictate")); ok("nobody listens any more", await later(async () => await ears() === 0), await ears()); await empty();
await mode("", "2s"); await click(p, "Dictate"); await open1(); await sing("Said while it loads"); await click(p, "Stop dictating"); ok("what is said while the model loads isn't lost", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "Said while it loads"), await box(p)); await mode("", "0s"); await shut(); await empty();

// answers that get lost, a server that has forgotten, and starting again at once
await click(p, "Dictate"); await open1(); await p.evaluate(() => { window.lose = 2; }); await sing("Six herons"); await p.evaluate(async () => { await fetch(`/chat/speech/hear?drop=1&id=${window.earId}`, { method: "POST" }); }); await wait(700); await sing("stand still"); await p.evaluate(() => { window.lose = 1; }); await click(p, "Stop dictating"); await shut();
ok("no word comes twice or gets lost", /^Six herons\s*stand still$/.test(await box(p)), await box(p)); await empty();
await go("/chat"); await mode("", "3s"); await click(p, "Dictate"); await open1(); await sing("say early"); await sees(/./, '[data-ec="composer"]'); await click(p, "Stop dictating"); await click(p, "Dictate"); await wait(1500); ok("dictating again at once shows that it listens", await has(p, "Stop dictating") && await p.evaluate(() => window.mics) === 1, await p.evaluate(() => window.mics)); await click(p, "Stop dictating"); await mode("", "0s"); await shut(); await empty();
await go("/chat"); await p.evaluate(() => { window.asks = 1200; }); await click(p, "Dictate"); await click(p, "Talk"); await wait(3000); await click(p, "End"); await wait(800); ok("a microphone that is allowed late is let go too", await p.evaluate(() => window.mics) === 0, await p.evaluate(() => window.mics)); await p.evaluate(() => { window.asks = 0; });

// --- reading aloud
await p.evaluate(s => { const t = document.querySelector('[data-ec="composer"] textarea'); t.focus(); document.execCommand("insertText", false, s); }, `say Low tide is at ${id}. The boats lie on the sand until it turns.`); await click(p, "Send"); await idle(p); await calm(); n = (await said()).length;
await click(p, "Read aloud"); ok("a reply is read out", await later(async () => (await said()).slice(n).some(x => x.Input.includes(id)))); await until(p, () => window.played.length > 0); await click(p, "Stop reading"); await wait(300); const heard = await p.evaluate(() => window.played.length); await wait(700);
ok("until it is stopped", await has(p, "Read aloud") && await p.evaluate(() => window.played.length) === heard); await click(p, "Read aloud"); await until(p, () => window.played.length > 0); await click(p, "Pause reading"); await wait(9000); ok("it can be paused", await has(p, "Go on reading") && await has(p, "Stop reading")); await click(p, "Go on reading"); ok("and it ends by itself", await until(p, () => [...document.querySelectorAll("button")].some(b => b.innerText.trim() === "Stop reading")) && await until(p, () => ![...document.querySelectorAll("button")].some(b => b.innerText.trim() === "Stop reading")));

// --- talking
await go("/chat"); await p.evaluate(() => { window.echo = true; }); await click(p, "Talk"); await open1(); await sing("say Herons stand still in the water. They wait for fish to come, and they wait for a long time.");
ok("a spoken message goes by itself", await sees(/Herons stand still/, '[data-ec="turn"]')); ok("and is answered aloud", await sees(/Speaking/, '[data-ec="voice"]') && await later(async () => (await said()).at(-1).Input.includes("wait for"))); await axe(p, "talking"); await fits(p, "talking"); await shot("talk");
await wait(1500); ok("its own voice in the microphone doesn't stop it", /Speaking/.test(await text(p, '[data-ec="voice"]')), await text(p, '[data-ec="voice"]')); ok("then it listens", await sees(/Listening/, '[data-ec="voice"]'));
await p.evaluate(() => { window.echo = false; }); await sing("say The tide comes in at six and it goes out at noon. The boats lie on the sand. The gulls walk about between them and look for something to eat."); await sees(/Speaking/, '[data-ec="voice"]'); await wait(900); await calm(); await sing("stop say What about storks");
ok("it can be interrupted", await sees(/Listening|Thinking/, '[data-ec="voice"]') && await sees(/What about storks/, '[data-ec="turn"], [data-ec="voice"]'), await text(p, '[data-ec="voice"]')); ok("and what was said is the next message", await until(p, () => [...document.querySelectorAll('[data-ec="turn"]')].filter(x => /storks/.test(x.innerText)).length > 0));
await until(p, () => /Listening/.test(document.querySelector('[data-ec="voice"]')?.innerText)); await click(p, "Wait until I press Send", '[data-ec="voice"]'); await sing("say One thing"); await wait(2500); await sing("and another"); ok("it can wait for Send", await sees(/say One thing and another/, '[data-ec="voice"]'), await text(p, '[data-ec="voice"]'));
await click(p, "Send what I said"); ok("then all of it goes", await sees(/One thing and another/, '[data-ec="turn"]')); await click(p, "End"); ok("the end lets go of the microphone", await shut());
ok("the browser's own speech wasn't used", await browserUsed() === "0,0", await browserUsed());

// --- a language that Glimmer doesn't speak
await go("/chat"); await p.evaluate(s => { const t = document.querySelector('[data-ec="composer"] textarea'); t.focus(); document.execCommand("insertText", false, s); }, "say De boot is in de haven en het is niet ver van het strand."); await click(p, "Send"); await idle(p); n = (await said()).length; await click(p, "Read aloud"); ok("the browser reads what Glimmer can't", await until(p, () => window.spoken.some(x => /De boot/.test(x)))); ok("and Glimmer isn't asked", (await said()).length === n);

// --- notes
await go("/chat"); await option("Take notes from talk"); await open1(); await sing("We meet on Friday"); await sing("Ada brings the charts", 1); await sing(`And ${id} brings oars`, 1); await click(p, "Make notes"); ok("notes become a message", await sees(/Turn this recording into notes/, '[data-ec="turn"]')); await idle(p);
await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] button, [data-ec="turn"] a')].find(x => /Recording/.test(x.innerText)).click()); ok("with the last sentence", await sees(new RegExp(`And ${id} brings oars`), dlg), await text(p, dlg)); await p.keyboard.press("Escape"); await wait(300);
await go("/chat"); await option("Take notes from talk"); await open1(); await sing("Forget this"); await click(p, "Throw it away"); await wait(2500); await go("/chat"); await option("Take notes from talk"); await open1(); await wait(500); ok("notes that were thrown away stay away", !/Forget/.test(await text(p, '[data-ec="notes"]'))); await click(p, "Throw it away"); await shut();

// --- a recording: written down from the file
const tones = (s, rate) => Buffer.concat([...Buffer.from(s)].flatMap(v => [v >> 4, v & 15].map((half, j) => { const b = Buffer.alloc(rate * 0.03 * 2), f = 500 + 100 * (half + 16 * j); for (let k = 0; k < rate * 0.03; k++) b.writeInt16LE(Math.round(9000 * Math.sin(2 * Math.PI * f * k / rate)), k * 2); return b; })));
const dir = mkdtempSync(join(tmpdir(), "voice-")), rate = 48000, sound = Buffer.concat([tones("Tide at nine", rate), Buffer.alloc(rate * 2 * 330), tones(`and ${id} at ten`, rate), Buffer.alloc(rate * 2)]), head = Buffer.alloc(44);
head.write("RIFF", 0); head.writeUInt32LE(36 + sound.length, 4); head.write("WAVEfmt ", 8); head.writeUInt32LE(16, 16); head.writeUInt16LE(1, 20); head.writeUInt16LE(1, 22); head.writeUInt32LE(rate, 24); head.writeUInt32LE(rate * 2, 28); head.writeUInt16LE(2, 32); head.writeUInt16LE(16, 34); head.write("data", 36); head.writeUInt32LE(sound.length, 40);
writeFileSync(join(dir, "memo.wav"), Buffer.concat([head, sound]));
await go("/chat"); const [pick] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), p.evaluate(() => document.querySelector('[data-ec="composer"] input[type="file"]').click())]); await pick.accept([join(dir, "memo.wav")]);
ok("a sound file can be written down by Glimmer", await sees(/Glimmer can write down/, dlg), await text(p, dlg)); await axe(p, "a recording"); await shot("recording"); const from = Date.now(); await click(p, "Write down what is said", dlg); ok("five and a half minutes take seconds", await until(p, () => /memo, written down/.test(document.querySelector('[data-ec="composer"]').innerText)) && Date.now() - from < 10000, [Date.now() - from, await text(p, dlg)]);
await click(p, "memo, written down.txt", '[data-ec="composer"]'); ok("with the times", await sees(new RegExp(`\\[0:00\\] Tide at nine[^]*\\[5:3\\d\\] and ${id} at ten`), dlg), await text(p, dlg)); await p.keyboard.press("Escape"); await wait(300); await click(p, "Remove memo, written down.txt", '[data-ec="composer"]'); await wait(400);

// --- in Lockdown it stays: nothing leaves the house
await go("/chat?view=settings"); await click(p, "Lockdown"); await wait(900); await go("/chat"); await click(p, "Dictate"); ok("Lockdown leaves Glimmer's hearing on", await open1()); await sing("still here"); ok("and it hears", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "still here"), await box(p)); await click(p, "Stop dictating"); await shut(); await empty(); ok("not the browser", await browserUsed() === "0,0"); await go("/chat?view=settings"); await click(p, "Lockdown"); await wait(900);

// --- a browser that has no speech of its own
await go("/chat"); await p.evaluate(() => { window.name = "bare"; }); await go("/chat"); ok("a browser without a recogniser can dictate and talk", await until(p, () => ["Dictate", "Talk"].every(n => [...document.querySelectorAll('[data-ec="composer"] button')].some(b => b.innerText.trim() === n && b.checkVisibility()))), await text(p, '[data-ec="composer"]')); await fits(p, "the buttons"); await p.evaluate(() => { window.name = ""; });

// --- when it breaks off, and when it isn't there
await go("/chat?view=settings"); await mode("cut"); n = (await said()).length; await click(p, "Hear it"); ok("a voice that breaks off goes on from there", await later(async () => (await said()).length === n + 2) && await until(p, () => window.spoken.length === 1), [await said().then(l => l.slice(n)), await p.evaluate(() => window.spoken)]);
await mode("off"); await go("/chat"); await click(p, "Dictate"); ok("without Glimmer the browser listens", await until(p, () => !!window.ear()), await text(p, '[role="alert"]')); await p.evaluate(() => window.say("from the browser")); ok("and its words count", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "from the browser"), await box(p)); ok("Glimmer's microphone is let go", await shut()); await click(p, "Stop dictating"); await wait(300); await empty();
await go("/chat?view=settings"); await click(p, "Hear it"); ok("and the browser speaks", await until(p, () => window.spoken.length === 1)); await mode(""); ok("it is used again when it is back", await ready());

// --- the owner may prefer the browser's
await select("Who speaks", "browser"); await select("Who listens", "browser"); n = (await said()).length; await click(p, "Hear it"); ok("the browser speaks when the owner wants that", await until(p, () => window.spoken.length === 1) && (await said()).length === n); await go("/chat"); await click(p, "Dictate"); ok("and listens", await until(p, () => !!window.ear()) && await p.evaluate(() => window.mics) === 0); await click(p, "Stop dictating"); await wait(300);
await go("/chat?view=settings"); await select("Who speaks", ""); await select("Who listens", ""); await select("Glimmer's voice", "");
await finish();

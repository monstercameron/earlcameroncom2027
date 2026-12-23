// Drawing: on a blank sheet, on a picture in the message box, and on one that
// is in the chat already.
import { ok, open, click, has, text, ask, send, idle, axe, fits, finish, until, wait, phone, find } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/draw-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const board = async () => { await until(p, () => document.querySelector('[data-ec="draw"] canvas')?.width > 300 || document.querySelector('[data-ec="draw"] canvas')?.width === 200); await wait(200); return p.evaluate(() => { const r = document.querySelector('[data-ec="draw"] canvas').getBoundingClientRect(); return [r.left, r.top, r.width, r.height]; }); };
const drag = async (a, b, via = []) => { const [x, y, w, h] = await board(), at = q => [x + q[0] * w, y + q[1] * h]; await p.mouse.move(...at(a)); await p.mouse.down(); for (const v of [...via, b]) await p.mouse.move(...at(v), { steps: 6 }); await p.mouse.up(); await wait(60); };
const color = (x, y) => p.evaluate((x, y) => { const c = document.querySelector('[data-ec="draw"] canvas'); return [...c.getContext("2d").getImageData(Math.round(x * c.width), Math.round(y * c.height), 1, 1).data].slice(0, 3); }, x, y);
const near = (a, b) => a.every((v, i) => Math.abs(v - b[i]) < 25), red = [217, 45, 32], black = [17, 17, 17], white = [255, 255, 255];
const pick = async (label, v) => { const s = (await p.evaluateHandle(l => [...document.querySelectorAll('[data-ec="draw"] select')].find(x => x.labels[0].innerText.trim() === l), label)).asElement(); await s.select(v); await wait(80); };
const files = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="attached"] img')].map(x => x.alt));

// --- a blank sheet
await click(p, "Options"); await click(p, "Draw…"); await board(); ok("nothing to keep yet", await p.evaluate(() => [...document.querySelectorAll('[data-ec="draw"] button')].find(b => b.innerText.trim() === "Add to the message").disabled));
await drag([.1, .5], [.4, .5], [[.25, .2]]); await click(p, "Box", '[data-ec="draw"]'); await pick("Colour", "#D92D20"); await drag([.5, .2], [.9, .8]);
ok("a box in red", near(await color(.7, .2), red), await color(.7, .2)); await click(p, "Cover", '[data-ec="draw"]'); await pick("Colour", "#111111"); await drag([.6, .4], [.8, .6]); ok("a part covered", near(await color(.7, .5), black));
await click(p, "Undo", '[data-ec="draw"]'); ok("taken back", near(await color(.7, .5), white)); await click(p, "Redo", '[data-ec="draw"]'); ok("and put again", near(await color(.7, .5), black));
await click(p, "Text", '[data-ec="draw"]'); await until(p, () => !!document.querySelector('[data-ec="draw"] input')); await p.type('[data-ec="draw"] input', "Harbour"); await drag([.1, .8], [.1, .8]);
ok("words", await p.evaluate(() => { const c = document.querySelector('[data-ec="draw"] canvas'), d = c.getContext("2d").getImageData(c.width * .1, c.height * .75, c.width * .15, c.height * .1).data; let n = 0; for (let i = 0; i < d.length; i += 4) if (d[i] < 60) n++; return n > 100; }));
await axe(p, "drawing"); await fits(p, "drawing"); await shot("blank");
// with the keyboard
await click(p, "Line", '[data-ec="draw"]'); await p.focus('[data-ec="draw"] canvas'); for (const k of ["Enter", "ArrowUp", "ArrowUp", "ArrowUp", "Enter"]) await p.keyboard.press(k); await p.evaluate(() => document.activeElement.blur()); await wait(100);
ok("a line without a mouse", near(await color(.5, .47), black), await color(.5, .47)); await click(p, "Add to the message", '[data-ec="draw"]');
ok("it is in the message box", await until(p, () => [...document.querySelectorAll('[data-ec="attached"] img')].some(x => x.alt === "Drawing.png" && x.naturalWidth)), await files());

// --- on that picture, in its place
await click(p, "Draw on it", '[data-ec="attached"]'); await until(p, () => document.querySelector('[data-ec="draw"] canvas')?.width > 300); await wait(400); ok("the picture is on the board", near(await color(.7, .2), red), await color(.7, .2));
await click(p, "Arrow", '[data-ec="draw"]'); await pick("Thickness", "3"); await drag([.1, .1], [.4, .1]); ok("an arrow", near(await color(.25, .1), red)); await shot("over"); await click(p, "Add to the message", '[data-ec="draw"]');
ok("the marked one takes its place", await until(p, () => { const l = [...document.querySelectorAll('[data-ec="attached"] img')].map(x => x.alt); return l.length === 1 && l[0] === "Drawing marked.png"; }), await files());
await send(p, "say I see an arrow."); await idle(p); ok("it is sent", await until(p, () => !!document.querySelector('[data-ec="turn"] img, article img')));

// --- on one in the chat
await click(p, "More for your message"); await click(p, "Draw on the picture"); await until(p, () => document.querySelector('[data-ec="draw"] canvas')?.width > 300); await wait(400); await click(p, "Oval", '[data-ec="draw"]'); await drag([.2, .2], [.6, .6]); ok("an oval", near(await color(.4, .2), red), await color(.4, .2)); await click(p, "Add to the message", '[data-ec="draw"]');
ok("goes into the next message", await until(p, () => document.querySelectorAll('[data-ec="attached"] img').length === 1)); await fits(p, "after drawing");
await finish();

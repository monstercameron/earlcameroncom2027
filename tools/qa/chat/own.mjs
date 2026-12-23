// Sheets, slides and boards beside the chat: asking about a part of one,
// the model looking at one, and saving one as a picture.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, phone } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/own-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7);
const write = async (name, kind, content) => {
  if (phone && await has(p, "Close the canvas")) await click(p, "Close the canvas");
  await ask(p, `call write_document ${JSON.stringify({ name, title: name, kind, content })}\nsay Done.`);
  if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), name);
};
const frame = async sel => { for (let i = 0; i < 100; i++) { const o = await p.$('[data-ec="doc"] iframe[data-canvas]'), f = o && await o.contentFrame(); if (f && await f.$(sel).catch(() => null)) return f; await wait(100); } };
const press = async (f, sel) => { const e = await f.$(sel); await e.evaluate(x => x.scrollIntoView({ block: "center", inline: "center" })); await wait(80); await e.click(); };
const picked = re => until(p, re => new RegExp(re).test(document.querySelector('[data-ec="doc-ask"]')?.innerText), re);

// --- a sheet
await write("Tides" + word, "sheet", "@@ style A1:B1 bold fill=#00FF00\nDay,High\nMonday,4.2\nTuesday,=B2*2\n@@ chart x\n");
let f = await frame("td[data-r]"); await press(f, 'td[data-r="1"][data-c="0"]'); await p.keyboard.down("Shift"); await p.keyboard.press("ArrowRight"); await p.keyboard.press("ArrowDown"); await p.keyboard.up("Shift");
await press(f, '[data-do="ask"]'); ok("chosen cells are quoted", await picked("Cells A2:B3 of the sheet “Sheet1”"), await text(p, '[data-ec="doc-ask"]')); await axe(p, "asking about cells"); await fits(p, "asking about cells"); await shot("cells");
await p.type('[data-ec="doc-ask"] input', "say Four point two."); await p.keyboard.press("Enter"); ok("and asked about, with what is in them", await until(p, () => /Monday\t4\.2/.test(document.body.textContent) && /=B2\*2 → 8\.4/.test(document.body.textContent)));
await until(p, () => !document.querySelector('[data-ec="live"]'));

// --- the model looks
const seen = async () => {
  await until(p, () => !!document.querySelector('[data-ec="turn"]:last-of-type img, article:last-of-type img')); await wait(500);
  return p.evaluate(async () => { const s = [...document.querySelectorAll('[data-ec="turn"] img')].at(-1)?.src; if (!s) return null; const i = new Image(); i.src = s; await i.decode(); const c = document.createElement("canvas"); c.width = i.naturalWidth; c.height = i.naturalHeight; const g = c.getContext("2d"); g.drawImage(i, 0, 0); const d = g.getImageData(0, 0, c.width, c.height).data; let green = 0, yellow = 0; for (let k = 0; k < d.length; k += 4) { if (d[k] < 40 && d[k + 1] > 230 && d[k + 2] < 40) green++; if (d[k] > 240 && d[k + 1] > 200 && d[k + 2] > 90 && d[k + 2] < 150) yellow++; } return { w: c.width, h: c.height, green, yellow }; });
};
const look = async name => { if (phone && await has(p, "Close the canvas")) await click(p, "Close the canvas"); await ask(p, `call look_at_page ${JSON.stringify({ name })}\nsay I saw it.`); };
await look("Tides" + word); let s = await seen(); ok("it sees a sheet", s?.w > 1000 && s.green > 1500, s); await shot("sheet");

// --- a board
await write("Plan" + word, "board", '{"type":"note","id":"a","text":"Paint the hull","x":0,"y":0,"color":"yellow"}\n{"type":"note","id":"b","text":"Launch","x":300,"y":0,"color":"blue"}');
f = await frame('[data-id="a"]'); await press(f, '[data-id="a"]'); await press(f, '[data-do="ask"]'); ok("a note is quoted", await picked("Note on the board"), await text(p, '[data-ec="doc-ask"]')); await click(p, "Never mind", '[data-ec="doc"]');
await look("Plan" + word); s = await seen(); ok("it sees a board", s?.yellow > 10000, s);

// --- slides
await write("Deck" + word, "slides", "# Harbour\n\nWelcome\n\n---\n\n## Boats\n\n- Big\n- Small\n");
f = await frame("[data-slide]"); await press(f, '[data-under]:nth-of-type(1) [data-do="ask"], [data-under] [data-do="ask"]'); ok("a slide is quoted", await picked("Slide 1 of 2"), await text(p, '[data-ec="doc-ask"]')); await click(p, "Never mind", '[data-ec="doc"]');
await look("Deck" + word); ok("it sees the slides", await until(p, w => document.body.innerText.includes(`Looked at slides 1, 2 of “Deck${w}”`), word), (await text(p, '[data-ec="turn"]')).slice(-300));
await finish();

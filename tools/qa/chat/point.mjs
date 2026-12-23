// Pointing at a part of a page in a canvas, and the model looking at a page.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, phone, size } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/point-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const inside = async (f, fn, ...a) => { for (let i = 0; i < 60; i++) { const v = await f.evaluate(fn, ...a).catch(() => null); if (v) return v; await wait(100); } return null; };
const page = async () => { for (let i = 0; i < 100; i++) { const o = (await p.$('[data-ec="doc"] iframe')), f = o && await o.contentFrame(), n = f && f.childFrames()[0]; if (n && await n.evaluate(() => document.readyState === "complete" && !!document.querySelector("button")).catch(() => false)) return n; await wait(100); } };
const html = `<!doctype html><title>Kiosk</title><style>:root{--ink:#aa0000}body{margin:0;font:20px sans-serif;background:#ffe}h1{color:var(--ink)}#bar{background:rgb(0,128,0);height:60px;margin:0}</style><h1>Kiosk</h1><p id="bar"></p><form><button type="button" class="buy">Buy a ticket</button> <input value="1"></form><canvas width="40" height="40"></canvas><script>const g=document.querySelector("canvas").getContext("2d");g.fillStyle="rgb(0,0,255)";g.fillRect(0,0,40,40);document.querySelector(".buy").onclick=()=>{document.body.dataset.bought="yes"}</script>`;
await ask(p, `call write_document ${JSON.stringify({ name: "kiosk", title: "Kiosk", kind: "html", content: html })}\nsay Done.`);
if (phone) await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith("Kiosk")).at(-1).click());

// --- pointing
let f = await page(); ok("the page is there", !!f);
await click(p, "Point", '[data-ec="doc"]'); ok("the button says that it is on", await until(p, () => [...document.querySelectorAll('[data-ec="doc"] button')].some(x => x.innerText.trim() === "Point" && x.ariaPressed === "true")));
ok("something has a frame at once", await inside(f, () => [...document.body.children].some(x => x.ariaHidden === "true" && x.offsetWidth > 20))); await shot("on");
await (await f.$(".buy")).click(); ok("what was pressed is quoted", await until(p, () => /button: “Buy a ticket”/.test(document.querySelector('[data-ec="doc-ask"]')?.innerText)), await text(p, '[data-ec="doc-ask"]'));
ok("the page didn't take the press", await f.evaluate(() => !document.body.dataset.bought)); ok("pointing is over", await until(p, () => ![...document.querySelectorAll('[data-ec="doc"] button')].some(x => x.innerText.trim() === "Point" && x.ariaPressed === "true")) && await f.evaluate(() => ![...document.body.children].some(x => x.ariaHidden === "true")));
await axe(p, "a part of a page is picked"); await fits(p, "a part of a page is picked"); await shot("picked");
await (await f.$(".buy")).click(); ok("the page works again", await inside(f, () => document.body.dataset.bought === "yes"));
await click(p, "Never mind", '[data-ec="doc"]'); await click(p, "Point", '[data-ec="doc"]'); await wait(400); await p.keyboard.press("Tab"); await p.keyboard.press("ArrowUp"); await p.keyboard.press("Enter");
ok("the keyboard works too", await until(p, () => /form: “Buy a ticket”/.test(document.querySelector('[data-ec="doc-ask"]')?.innerText)), await text(p, '[data-ec="doc-ask"]'));
await click(p, "Never mind", '[data-ec="doc"]'); await click(p, "Point", '[data-ec="doc"]'); await wait(300); await p.keyboard.press("Escape"); ok("Escape stops", await until(p, () => [...document.querySelectorAll('[data-ec="doc"] button')].some(x => x.innerText.trim() === "Point" && x.ariaPressed === "false")));
await click(p, "Point", '[data-ec="doc"]'); await wait(200); await (await f.$("h1")).click(); await until(p, () => !!document.querySelector('[data-ec="doc-ask"] input'));
await p.type('[data-ec="doc-ask"] input', "say Bigger it is."); await p.keyboard.press("Enter"); ok("a change to it is asked for in the chat", await until(p, () => /<h1>Kiosk<\/h1>/.test(document.querySelector('[data-ec="turns"], main, body').textContent) && /about the quoted passage of the canvas “Kiosk”/.test(document.body.textContent)));
await until(p, () => !document.querySelector('[data-ec="live"]'));

// --- the model looks
if (phone) await click(p, "Close the canvas");
const pics = () => p.evaluate(() => document.querySelectorAll('[data-ec="turn"] img').length);
const look = async phone => {
  await ask(p, `call look_at_page ${JSON.stringify({ name: "kiosk", phone })}\nsay I saw it.`);
  await until(p, () => !!document.querySelector('[data-ec="turn"]:last-of-type img, article:last-of-type img')); await wait(500);
  const src = await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] img')].at(-1)?.src); if (!src) { ok("a picture of the page", false, (await text(p, '[data-ec="turn"]')).slice(-400)); return {}; }
  return p.evaluate(async src => { const i = new Image(); i.src = src; await i.decode(); const c = document.createElement("canvas"); c.width = i.naturalWidth; c.height = i.naturalHeight; const g = c.getContext("2d"); g.drawImage(i, 0, 0); const d = g.getImageData(0, 0, c.width, c.height).data, n = {}; for (let k = 0; k < d.length; k += 4) { const [r, gr, b] = [d[k], d[k + 1], d[k + 2]]; if (r < 40 && gr > 100 && b < 40) n.green = (n.green || 0) + 1; if (r < 40 && gr < 40 && b > 220) n.blue = (n.blue || 0) + 1; if (r > 140 && gr < 60 && b < 60) n.red = (n.red || 0) + 1; if (r > 245 && gr > 245 && b > 220 && b < 245) n.paper = (n.paper || 0) + 1; } return { w: c.width, h: c.height, ...n }; }, src);
};
const wideShot = await look(false); ok("it sees the page: its size, colours, words and drawing", wideShot.w > 1000 && wideShot.green > 40000 && wideShot.blue > 900 && wideShot.red > 200 && wideShot.paper > 100000, wideShot); await wait(300); await shot("looked");
const small = await look(true); await shot("small"); ok("and as on a phone", small.w < 420 && small.green > 10000, small);
await finish();

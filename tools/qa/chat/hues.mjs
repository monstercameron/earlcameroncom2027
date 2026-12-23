// Splashes of colour: each place, card and kind of entry has its own, in
// light and in dark, and everything stays readable.
import { ok, open, click, ask, axe, fits, finish, until, wait, phone, base } from "./lib.mjs";

const p = await open("/chat"), w = Math.random().toString(36).slice(2, 7);
const day = n => { const d = new Date(Date.now() + n * 864e5); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`; };
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/hues-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const theme = () => p.evaluate(() => document.querySelector("[data-theme]").dataset.theme);
await ask(p, `call save_todos {"todos":[{"title":"Late ${w}","day":"${day(-2)}"},{"title":"Now ${w}","day":"${day(0)}"},{"title":"Rope ${w}","list":"Boat ${w}"}]}\ncall save_plans {"plans":[{"title":"Lunch ${w}","start":"${day(1)}T13:00"}]}\ncall save_trip {"title":"Faro ${w}","from":"${day(20)}","parts":[{"kind":"flight","title":"TP ${w}","start":"${day(20)}T08:00"},{"kind":"stay","title":"Hotel ${w}","start":"${day(20)}T15:00"}]}\ncall save_note {"title":"Knots ${w}","text":"Bowline","tags":["boat","ropes","${w}"]}\ncall save_people {"people":[{"name":"Ana ${w}","birthday":"${day(5).slice(5)}"},{"name":"Rui ${w}"}]}\ncall show_notebook {"kind":"todo"}\nsay Kept.`);
const chat = await p.evaluate(() => location.pathname + location.search);
const start = await theme();
for (const t of [start, start === "dark" ? "light" : "dark"]) {
  if (await theme() !== t) { await p.goto(base + "/chat", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(800); const b = await p.evaluateHandle(() => [...document.querySelectorAll("button")].find(b => /theme|dark|light|contrast/i.test(b.ariaLabel || "") && b.checkVisibility())); if (b.asElement()) await b.asElement().click(); await wait(500); }
  ok("the theme is " + t, await theme() === t, await theme());
  for (const [name, path, sel] of [["new", "/chat", '[data-ec="composer"]'], ["planner", "/chat?view=notebook", '[data-ec="todo"]'], ["notes", "/chat?view=notebook&k=note", '[data-ec="notes"] li'], ["journal", "/chat?view=notebook&k=journal", '[data-ec="page"]'], ["trips", "/chat?view=notebook&k=trip", '[data-ec="trips"] li'], ["people", "/chat?view=notebook&k=person", '[data-ec="people"] li'], ["calendar", "/chat?view=calendar", '[data-day]'], ["tasks", "/chat?view=tasks", '[data-ec="ideas"]'], ["memory", "/chat?view=memory", "h2"]]) {
    await p.goto(base + path, { waitUntil: "domcontentloaded" }); ok(`${name} is there`, await until(p, s => !!document.querySelector(s), sel)); await wait(600); await axe(p, `${name}, ${t}`); await fits(p, `${name}, ${t}`); await shot(`${name}-${t}`);
    if (name === "planner") { ok("what is late is red", await p.evaluate(() => { const s = [...document.querySelectorAll('[data-ec="planner"] section')].find(s => /^Late/.test(s.innerText)); return s?.dataset.hue === "red" && /Since/.test(s.innerText); })); ok("so has the place in the menu", await p.evaluate(() => { const e = document.querySelector(`[data-ec="place"][aria-current="page"]`); return /gradient/.test(getComputedStyle(e).backgroundImage); })); ok("a tab has its colour", await p.evaluate(() => { const c = getComputedStyle(document.querySelector('[data-ec="tab"][aria-current="page"]')); return c.borderBlockEndColor !== c.color; })); }
    if (name === "trips") { await click(p, `Faro ${w}`); ok("parts of a trip differ", await until(p, () => { const l = [...document.querySelectorAll('[data-ec="leg"] > :last-child')].map(x => getComputedStyle(x).borderInlineStartColor); return l.length === 2 && l[0] !== l[1]; })); await axe(p, `a trip, ${t}`); await shot(`trip-${t}`); }
  }
  if (!phone) { await p.goto(base + chat, { waitUntil: "domcontentloaded" }); ok("cards keep their colours", await until(p, () => new Set([...document.querySelectorAll('[data-ec="card"]')].map(x => x.dataset.hue)).size >= 3)); await wait(700); await axe(p, `cards, ${t}`); await shot(`cards-${t}`); }
}
await finish();

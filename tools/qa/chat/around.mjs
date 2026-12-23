// Archives, places on a map, pictures from the web and searches of sources.
// It asks the real services a few things.
import { ok, open, click, text, ask, axe, fits, finish, until, wait, phone } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/around-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const code = js => `call run_code ${JSON.stringify({ code: js })}\nsay done`;

await ask(p, code(`writeCSV("sales.csv", [{item:"pear", sold:3},{item:"plum", sold:4}]); writeFile("read.md", "# Hello"); writeZIP("work.zip", ["sales.csv", "read.md"]);`));
ok("an archive to download", await sees(/work\.zip/, '[data-ec="turn"]'));
await ask(p, code(`print(unzip("work.zip").join("+"), sum(readCSV(extract("work.zip", "sales.csv")).map(r => r.sold)))`));
await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] details:not([open]) > summary')].forEach(x => x.click())); await wait(500);
ok("and what is in it is read", await sees(/sales\.csv\+read\.md 7/), (await text(p, '[data-ec="turn"]')).slice(-500));

await ask(p, 'call find_places {"what":"museum","near":"Lisbon, Portugal"}\nsay The first is close.');
const map = '[data-ec="map"]', spot = () => p.evaluate(() => { const l = [...document.querySelectorAll('[data-ec="map"] image')]; return { n: l.length, ok: l.filter(x => x.getBoundingClientRect().width > 50).length, at: document.querySelector('[data-ec="map"] svg > g')?.getAttribute("transform"), pins: document.querySelectorAll('[data-ec="pin"]').length }; });
ok("a map", await until(p, () => document.querySelectorAll('[data-ec="map"] image').length > 2), await spot());
await p.evaluate(() => document.querySelector('[data-ec="map"]').scrollIntoView({ block: "center" })); await wait(1500);
const a = await spot(); ok("with pins", a.pins > 2 && a.ok > 2, a); await shot("map"); await axe(p, "a map"); await fits(p, "a map");
const r = await p.evaluate(s => { const b = document.querySelector(s).getBoundingClientRect(); return [b.x + 40, b.y + b.height / 2]; }, map);
await p.mouse.move(...r); await p.mouse.down(); await p.mouse.move(r[0] + 60, r[1] + 10, { steps: 4 }); await p.mouse.move(r[0] + 120, r[1] + 20, { steps: 4 }); await p.mouse.up(); await wait(300);
const b = await spot(); ok("it moves with the pointer", a.at !== b.at, [a.at, b.at]);
await click(p, "Look closer"); await wait(800); { const s = await spot(); ok("and comes closer", s.ok > 2, s); await shot("closer"); }
await click(p, "Show all places"); await wait(600); ok("and goes back", (await spot()).at === a.at, [(await spot()).at, a.at]);
await p.evaluate(() => document.querySelectorAll('[data-ec="pin"]')[1].dispatchEvent(new MouseEvent("click", { bubbles: true }))); await wait(400);
ok("a pin picks its row", await p.evaluate(() => document.querySelectorAll('[data-ec="places"] > li')[1].dataset.on === "true")); await shot("pin");
await p.evaluate(() => document.querySelector(`[data-ec="map"]`).focus()); await p.keyboard.press("ArrowLeft"); await wait(200); ok("the arrow keys move it", (await spot()).at !== a.at);

await ask(p, 'call find_pictures {"query":"grey heron","count":3}\nsay These are herons.');
const pics = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"]')].at(-1).querySelectorAll("img").length);
ok("pictures from the web", await until(p, () => [...[...document.querySelectorAll('[data-ec="turn"]')].at(-1).querySelectorAll("img")].filter(x => x.naturalWidth > 50).length > 1), await pics()); await shot("pics"); await axe(p, "pictures from the web"); await fits(p, "pictures from the web");
await ask(p, 'call search_sources {"kind":"books","query":"seal morning farre"}\nsay It is a book [1].');
ok("a search of books", await sees(/Searched Open Library/)); await shot("books");
await finish();

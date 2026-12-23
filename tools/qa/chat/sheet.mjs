// Working on a spreadsheet in a canvas: ranges, looks, rows and columns,
// sorting, filtering, charts, sheets, undo, copy and paste.
import { ok, open, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/sheet-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7);
await ask(p, `call write_document ${JSON.stringify({ name: "stock" + word, title: "Stock " + word, kind: "sheet", content: "=== Stock ===\n@@ style A1:C1 bold fill=#D9E2F3\n@@ style C2:C5 format=$#,##0.00\nItem,Count,Price\nPears,10,1.5\nApples,4,2\nFigs,25,1200\nTotal,=SUM(B2:B4),=SUM(C2:C4)\n\n=== More ===\nA,B\n1,=Stock!B2*2\n" })}\nsay done`);
if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), "Stock " + word);
await until(p, () => !!new URLSearchParams(location.search).get("a"));
const id = await param(p, "a");
await p.goto(new URL("/canvas/" + id, p.url()).href, { waitUntil: "load" });

const v = (a, k = "v") => p.evaluate((a, k) => { const c = a.charCodeAt(0) - 65, r = +a.slice(1) - 1; return document.querySelector(`[data-pane]:not([hidden]) td[data-r="${r}"][data-c="${c}"]`)?.dataset[k] ?? null; }, a, k);
const at = async a => { const h = await p.evaluateHandle(a => { const t = document.querySelector(`[data-pane]:not([hidden]) td[data-r="${+a.slice(1) - 1}"][data-c="${a.charCodeAt(0) - 65}"]`); t.scrollIntoView({ block: "center", inline: "center" }); return t; }, a); const b = await h.boundingBox(); return [b.x + b.width / 2, b.y + b.height / 2]; };
const press = async a => p.mouse.click(...await at(a));
const range = async (a, b) => { await press(a); await p.keyboard.down("Shift"); await p.mouse.click(...await at(b)); await p.keyboard.up("Shift"); };
const said = re => until(p, re => new RegExp(re).test(document.querySelector("[data-said]").textContent), re);
const saved = async fn => { await p.evaluate(() => { document.querySelector("[data-said]").textContent = ""; }); await fn(); return said("^Saved$|^Not saved"); };
const button = d => p.click(`[data-do="${d}"]`);
const choose = (d, v) => p.select(`select[data-do="${d}"]`, v);
const csv = as => p.evaluate(async (id, as) => (await fetch(`/canvas/${id}/download${as}`)).text(), id, as || "");
const chosen = () => p.evaluate(() => document.querySelectorAll("[data-sel]").length);

// --- how it looks
ok("formulas and formats", await v("B5") === "39" && await v("C4") === "$1,200.00", [await v("B5"), await v("C4")]);
ok("a bold heading with a fill", await p.evaluate(() => { const s = getComputedStyle(document.querySelector('td[data-r="0"][data-c="0"]')); return s.fontWeight === "700" && s.backgroundColor === "rgb(217, 226, 243)" && s.color === "rgb(17, 17, 17)"; }));
await axe(p, "a sheet"); await fits(p, "a sheet"); await shot("first");

// --- choosing cells
await range("B2", "C4"); ok("Shift and a click choose a range", await chosen() === 6, await chosen());
ok("and say what it comes to", /B2:C4\. Sum 1,242.5, average 207.083, 6 filled/.test(await text(p, "[data-hint]")), await text(p, "[data-hint]"));
if (!phone) { const [x, y] = await at("A2"), [x2, y2] = await at("B4"), [x3, y3] = await at("A2"); await p.mouse.move(x3, y3); await p.mouse.down(); await p.mouse.move((x + x2) / 2, y + 10, { steps: 3 }); await p.mouse.move(x2, y2, { steps: 5 }); await p.mouse.up(); ok("dragging does too", await chosen() === 6, await chosen()); }
await press("A2"); await p.keyboard.down("Shift"); await p.keyboard.press("ArrowDown"); await p.keyboard.press("ArrowRight"); await p.keyboard.up("Shift"); ok("and Shift with the arrows", await chosen() === 4, await chosen());
await p.click('[data-pane]:not([hidden]) [data-col="1"]'); ok("a heading chooses its column", await chosen() === 10, await chosen());
await shot("chosen");

// --- changing them
await press("B2"); await p.keyboard.type("12"); await saved(() => p.keyboard.press("Enter")); ok("typing changes a cell and what follows from it", await v("B5") === "41", await v("B5"));
ok("Enter goes down", await p.evaluate(() => document.activeElement.dataset.r === "2" && document.activeElement.dataset.c === "1"));
await p.keyboard.press("ArrowRight"); ok("arrows go across", await p.evaluate(() => document.activeElement.dataset.c === "2"));
await range("A2", "A4"); await saved(() => button("bold")); ok("bold", await v("A3", "b") === "" && await v("B3", "b") === null); ok("the button says so", await p.evaluate(() => document.querySelector('[data-do="bold"]').ariaPressed === "true"));
await saved(() => button("bold")); ok("and not", await v("A3", "b") === null);
await saved(() => choose("fill", "#BBE5C3")); ok("a fill", await p.evaluate(() => getComputedStyle(document.querySelector('td[data-r="1"][data-c="0"]')).backgroundColor === "rgb(187, 229, 195)"));
await range("B2", "B4"); await saved(() => choose("format", "#,##0.00")); ok("a number format", await v("B2") === "12.00" && await v("B2", "f") === "12", await v("B2"));
await saved(() => choose("align", "center")); ok("alignment", await v("B2", "a") === "center"); await axe(p, "a sheet with looks"); await shot("looks");

// --- rows, columns, sorting
await press("B2"); await saved(() => choose("sort", "desc")); ok("sorted, the total stays last", await v("A2") === "Figs" && await v("A4") === "Apples" && await v("B5", "f") === "=SUM(B2:B4)", [await v("A2"), await v("A4"), await v("B5", "f")]);
await press("A3"); await saved(() => choose("cells", "rows+")); ok("a row put in, and the sum reaches further", await v("A3") === "" && await v("B6", "f") === "=SUM(B2:B5)", await v("B6", "f"));
await press("A3"); await saved(() => choose("cells", "rows-")); ok("and taken out", await v("B5", "f") === "=SUM(B2:B4)", await v("B5", "f"));
await press("B1"); await saved(() => choose("cells", "cols+after")); ok("a column put in", await v("D1") === "Price" && await v("D5", "f") === "=SUM(D2:D4)", await v("D5", "f"));
await press("C1"); await p.keyboard.type("Worth"); await saved(() => p.keyboard.press("Enter")); await p.keyboard.type("=B2*D2"); await saved(() => p.keyboard.press("Enter")); ok("a formula", await v("C2") === "30000", await v("C2"));
await range("C2", "C4"); await saved(async () => { await p.keyboard.down("Control"); await p.keyboard.press("d"); await p.keyboard.up("Control"); }); ok("filled down", await v("C4", "f") === "=B4*D4" && await v("C3") === "18", [await v("C4", "f"), await v("C3")]);
await press("C5"); await saved(() => button("sum")); ok("a total", await v("C5", "f") === "=SUM(C2:C4)", await v("C5", "f"));

// --- undo
await saved(() => button("undo")); ok("undone", await v("C5") === "", await v("C5")); await saved(() => button("redo")); ok("and done again", await v("C5", "f") === "=SUM(C2:C4)");
await saved(async () => { await p.keyboard.down("Control"); await p.keyboard.press("z"); await p.keyboard.up("Control"); }); ok("with the keys", await v("C5") === "");

// --- copy and paste
const clip = (type, t) => p.evaluate((type, t) => { const d = new DataTransfer(); if (t != null) d.setData("text/plain", t); (document.activeElement || document.body).dispatchEvent(new ClipboardEvent(type, { clipboardData: d, bubbles: true, cancelable: true })); return d.getData("text/plain"); }, type, t);
await range("B2", "C3"); const got = await clip("copy"); ok("copied as text for other programs", got === "25.00\t30000\n12.00\t18", got);
await press("F2"); ok("room to paste in", !!await v("F2", "r")); await saved(() => clip("paste", got)); ok("pasted here the formulas move along", await v("G2", "f") === "=F2*H2" && await v("F3", "f") === "12", [await v("G2", "f"), await v("F3", "f")]);
await range("F2", "G3"); await saved(() => p.keyboard.press("Delete")); ok("a range is cleared", await v("F2") === "" && await v("G3") === "");
await press("A7"); await saved(() => clip("paste", "x\t1\n\"two\nlines\"\t2\n")); ok("a table from elsewhere", await v("A7") === "x" && await v("A8") === "two\nlines" && await v("B8") === "2", await v("A8"));
await range("A7", "B8"); await saved(() => p.keyboard.press("Delete"));

// --- filter
await button("filter"); await p.type('[data-filter] th:nth-of-type(2) input', ">10"); const rows = () => p.evaluate(() => [...document.querySelectorAll("[data-pane]:not([hidden]) tbody tr:not([hidden])")].map(r => r.querySelector("td").textContent).join());
ok("a filter keeps the rows that fit", await rows() === "Item,Figs,Pears,Total", await rows()); ok("and says how many", /3 of 4 rows/.test(await text(p, "[data-said]")), await text(p, "[data-said]")); await axe(p, "a filtered sheet"); await shot("filter");
await button("filter"); ok("all of them again", (await rows()).includes("Apples"));

// --- charts
await range("A1", "B4"); await button("chart"); await p.waitForSelector("dialog[open]"); await axe(p, "a chart's questions"); await p.select('dialog [name="kind"]', "bar"); await p.type('dialog [name="title"]', "Crates"); await shot("ask"); await saved(() => p.click('dialog button[value="yes"]'));
ok("a chart", await until(p, () => { const i = document.querySelector("[data-charts] img"); return i?.complete && i.naturalWidth > 100; }), await p.evaluate(() => document.querySelector("[data-charts]")?.outerHTML)); await axe(p, "a sheet with a chart"); await shot("chart");
const src = await p.evaluate(() => document.querySelector("[data-charts] img").src); await press("B2"); await p.keyboard.type("50"); await saved(() => p.keyboard.press("Enter")); ok("it follows the cells", await until(p, s => { const i = document.querySelector("[data-charts] img"); return i.src !== s && i.complete && i.naturalWidth > 0; }, src));
ok("the CSV is plain", !/@@/.test(await csv()) && /Figs,50/.test(await csv()), await csv()); ok("Excel has it", (await csv("?as=xlsx")).startsWith("PK"));
await saved(() => p.click("[data-unchart]")); ok("and goes", await p.evaluate(() => !document.querySelector("[data-charts]")));

// --- sheets
await saved(() => choose("sheets", "sheet+")); ok("a new sheet, shown", await p.evaluate(() => document.querySelectorAll("[data-tab]").length === 3 && document.querySelectorAll("[data-tab]")[2].ariaSelected === "true"));
await saved(() => choose("sheets", "sheet-").then(() => p.waitForSelector("dialog[open]")).then(() => p.click('dialog button[value="yes"]'))); ok("deleted", await p.evaluate(() => document.querySelectorAll("[data-tab]").length === 2));
await p.click("#tab0"); await choose("sheets", "sheet="); await p.waitForSelector("dialog[open]"); await p.click("dialog input", { clickCount: 3 }); await p.type("dialog input", "Shop floor"); await saved(() => p.click('dialog button[value="yes"]')); await p.click("#tab1");
ok("renamed, and other sheets still find it", await v("B2", "f") === "='Shop floor'!B2*2" && await v("B2") === "100", [await v("B2", "f"), await v("B2")]);
await p.reload(); ok("it is all kept, and so is the open sheet", await until(p, () => document.querySelector("#tab1")?.ariaSelected === "true") && await v("B2") === "100");

// --- when the server can't be reached
await p.click("#tab0"); await press("A7"); await p.setOfflineMode(true); await p.keyboard.type("kept"); await p.keyboard.press("Enter"); ok("a change that can't be sent says so", await said("^Not saved yet")); await p.keyboard.type("too"); await p.keyboard.press("Enter");
await p.setOfflineMode(false); ok("and is sent later, in order", await until(p, () => document.querySelector("[data-said]").textContent === "Saved") && await v("A7") === "kept" && await v("A8") === "too", [await v("A7"), await v("A8")]);

// --- beside the chat
await p.goto(new URL("/chat?a=" + id, p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="doc"] iframe[data-canvas]'));
const inside = async () => (await (await p.$('[data-ec="doc"] iframe[data-canvas]')).contentFrame());
let f; for (let i = 0; i < 60; i++) { f = await inside(); if (f && await f.$("td[data-r]").catch(() => null)) break; await wait(100); }
const versions = () => p.evaluate(() => /(\d+) of (\d+)/.exec(document.querySelector('[data-ec="doc"]').innerText)?.[0]); const before = await versions();
await f.evaluate(() => { window.same = 1; }); await (await f.$('td[data-r="8"][data-c="0"]')).click(); await p.keyboard.type("beside"); await p.keyboard.press("Enter"); await until(f, () => document.querySelector("[data-said]").textContent === "Saved"); await wait(1800);
ok("a change beside the chat keeps the page", await (await inside()).evaluate(() => window.same === 1 && document.querySelector('td[data-r="8"][data-c="0"]').dataset.v === "beside" && document.activeElement.dataset.r === "9"), await (await inside()).evaluate(() => [window.same, document.activeElement.outerHTML.slice(0, 200)]));
ok("and the chat counts its versions", /of \d/.test(await versions() || ""), [before, await versions()]);
await p.evaluate(() => [...document.querySelectorAll('[data-ec="doc"] button')].find(b => b.innerText.trim() === "Source").click()); ok("its source too", await until(p, () => /beside/.test(document.querySelector('[data-ec="doc"] pre')?.innerText || "")));
await finish();

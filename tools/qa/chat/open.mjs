// Making canvases by hand: empty ones of every kind, and ones from files.
import { writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const dir = mkdtempSync(join(tmpdir(), "open-"));
const p = await open("/chat?view=documents");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/open-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7);
const inside = async sel => { for (let i = 0; i < 80; i++) { const o = await p.$('[data-ec="doc"] iframe[data-canvas]'), f = o && await o.contentFrame(); if (f && await f.$(sel).catch(() => null)) return f; await wait(100); } };
const panel = async () => { await p.goto(new URL("/chat?view=documents", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => /Open a file/.test(document.body.innerText)); await wait(400); };
const upload = async file => { const i = await p.evaluateHandle(() => [...document.querySelectorAll("label")].find(l => /Open a file/.test(l.textContent)).querySelector("input")); await i.uploadFile(file); await until(p, () => !!new URLSearchParams(location.search).get("a")); };

await panel(); await axe(p, "the canvases"); await fits(p, "the canvases"); await shot("panel");
for (const [name, sel] of [["Spreadsheet", "td[data-r]"], ["Slides", "[data-slide]"], ["Whiteboard", "[data-board] svg"], ["Web page", "iframe"]]) {
  await panel(); await click(p, "New"); await click(p, name); await p.waitForSelector("[role=\"dialog\"] input"); await p.type("[role=\"dialog\"] input", name + " " + word); await click(p, "Make it");
  ok("an empty one: " + name, !!await inside(sel), await text(p, '[data-ec="doc"]'));
}
await panel(); await click(p, "New"); await click(p, "Document"); await p.waitForSelector("[role=\"dialog\"] input"); await p.type("[role=\"dialog\"] input", "Notes " + word); await click(p, "Make it"); ok("a document, ready to write in", await until(p, () => !!document.querySelector('[data-ec="doc"] [contenteditable]')), await text(p, '[data-ec="doc"]'));

// --- from files
writeFileSync(join(dir, `crates-${word}.csv`), "Fruit;Crates\nPears;12\nFigs;30\n");
await panel(); await upload(join(dir, `crates-${word}.csv`)); let f = await inside("td[data-r]"); ok("a CSV file becomes a sheet", await f?.evaluate(() => document.querySelector('td[data-r="2"][data-c="1"]').dataset.v === "30")); await shot("csv");
await (await f.$('td[data-r="3"][data-c="1"]')).click(); await p.keyboard.type("=SUM(B2:B3)"); await p.keyboard.press("Enter"); await until(f, () => document.querySelector("[data-said]").textContent === "Saved");
const id = await param(p, "a"), save = async (id, as, name) => { const b = await p.evaluate(async (id, as) => { const b = new Uint8Array(await (await fetch(`/canvas/${id}/download?as=${as}`)).arrayBuffer()); let s = ""; for (const x of b) s += String.fromCharCode(x); return btoa(s); }, id, as); writeFileSync(join(dir, name), Buffer.from(b, "base64")); return join(dir, name); };
const xlsx = await save(id, "xlsx", `books-${word}.xlsx`); await panel(); await upload(xlsx); f = await inside("td[data-r]"); ok("an Excel file keeps its formulas", await f?.evaluate(() => { const d = document.querySelector('td[data-r="3"][data-c="1"]').dataset; return d.f === "=SUM(B2:B3)" && d.v === "42"; }));

// --- from a file in a message
await p.goto(new URL("/chat", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] input[type=file]')); await wait(500);
await (await p.$('[data-ec="composer"] input[type=file]')).uploadFile(xlsx); await until(p, w => document.querySelector('[data-ec="composer"]').innerText.includes(`books-${w}`), word); await wait(300);
await ask(p, `call write_document ${JSON.stringify({ name: "books", title: "Books " + word, kind: "sheet", file: `books-${word}.xlsx` })}\nsay Opened.`); if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), "Books " + word);
f = await inside("td[data-r]"); ok("Glimmer can open one too", await f?.evaluate(() => document.querySelector('td[data-r="3"][data-c="1"]').dataset.f === "=SUM(B2:B3)")); if (phone) await click(p, "Close the canvas");
const was = await param(p, "a"); await p.evaluate(w => [...document.querySelectorAll('[data-ec="turn"] a')].find(a => a.textContent.includes(`books-${w}`)).click(), word); await until(p, () => /Open as a canvas/.test(document.querySelector("[role=\"dialog\"]")?.innerText)); await wait(500); await axe(p, "a file"); await click(p, "Open as a canvas");
ok("and so can a press", await until(p, was => { const a = new URLSearchParams(location.search).get("a"); return a && a !== was; }, was) && !!await inside("td[data-r]") && await has(p, "Open in a tab") !== null);
await finish();

// Pictures and tables put into documents and slides by hand.
import { writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const dir = mkdtempSync(join(tmpdir(), "pieces-")), pic = join(dir, "red boat.png");
const p = await open("/chat");
writeFileSync(pic, Buffer.from(await p.evaluate(() => { const c = document.createElement("canvas"); c.width = c.height = 10; c.getContext("2d").fillRect(0, 0, 10, 10); return c.toDataURL().split(",")[1]; }), "base64"));
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/pieces-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7), doc = '[data-ec="doc"]';
const write = async (name, kind, content) => {
  if (phone && await has(p, "Close the canvas")) await click(p, "Close the canvas");
  await ask(p, `call write_document ${JSON.stringify({ name, title: name, kind, content })}\nsay Done.`);
  if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), name);
  await until(p, t => document.querySelector('[data-ec="doc"]')?.innerText.includes(t), name);
};
const raw = async () => p.evaluate(async id => (await fetch(`/canvas/${id}/download`)).text(), await param(p, "a"));

// --- a document
await write("Fleet " + word, "markdown", "# Boats\n\nThe end\n"); await click(p, "Edit", doc); await until(p, () => !!document.querySelector("[data-rich]")); await wait(300);
const caret = re => p.evaluate(re => { const e = [...document.querySelectorAll("[data-rich] :is(p,td,th)")].find(x => new RegExp(re).test(x.innerText)); document.querySelector("[data-rich]").focus(); getSelection().selectAllChildren(e); getSelection().collapseToEnd(); }, re);
await caret("The end"); await p.keyboard.press("Enter");
await click(p, "Table", doc); await click(p, "Put in a table"); ok("a table", await until(p, () => document.querySelectorAll("[data-rich] table tr").length === 3)); await axe(p, "a document with a table"); await fits(p, "a document with a table"); await shot("table");
await caret("^One"); await p.keyboard.press("Tab"); ok("Tab goes to the next cell", await p.evaluate(() => getSelection().anchorNode.parentElement.closest("th")?.innerText === "Two" || getSelection().anchorNode.innerText === "Two"));
await caret("^Three"); await p.keyboard.press("Tab"); await p.keyboard.type("Ada"); await p.keyboard.press("Tab"); await p.keyboard.type("12");
const table = async how => { await click(p, "Table", doc); await click(p, how); await wait(200); };
const shape = () => p.evaluate(() => [...document.querySelectorAll("[data-rich] table tr")].map(r => r.cells.length).join());
await table("Add a column after"); ok("a column more", await shape() === "4,4,4", await shape()); await p.keyboard.type("x"); await table("Add a row below"); ok("a row more", await shape() === "4,4,4,4", await shape());
await table("Delete the row"); ok("a row less", await shape() === "4,4,4", await shape()); await caret("^x$"); await table("Delete the column"); ok("a column less", await shape() === "3,3,3", await shape());
await caret("The end"); await (await p.$('[data-ec="doc"] [role=toolbar] input[type=file]')).focus(); await caret("The end"); await (await p.$('[data-ec="doc"] [role=toolbar] input[type=file]')).uploadFile(pic);
ok("a picture", await until(p, () => { const i = document.querySelector("[data-rich] img"); return i?.complete && i.naturalWidth === 10; })); await shot("picture"); await axe(p, "a document with a picture");
await click(p, "Done", doc); await until(p, () => !document.querySelector("[data-rich]")); await wait(500); const md = await raw();
ok("all of it is Markdown", /\| One \| Two \| Three \|\n\|( ?-+ ?\|)+\n\| Ada \| 12 \|\s+\|/.test(md) && /!\[red boat\]\((\/chat\/file\/)?[\w-]+\)/.test(md), md); ok("and shown", await until(p, () => { const i = document.querySelector('[data-ec="doc"] [data-ec="md"] img'); i?.scrollIntoView(); return i?.naturalWidth === 10 && !!document.querySelector('[data-ec="doc"] [data-ec="md"] table'); }), await p.evaluate(() => document.querySelector('[data-ec="doc"] [data-ec="md"]')?.outerHTML.slice(0, 1500)));

// --- slides
await write("Talk " + word, "slides", "# Boats\n\nHello\n\n---\n\n# Two\n");
const frame = async sel => { for (let i = 0; i < 100; i++) { const o = await p.$('[data-ec="doc"] iframe[data-canvas]'), f = o && await o.contentFrame(); if (f && await f.$(sel).catch(() => null)) return f; await wait(100); } };
const f = await frame("[data-under]"); await f.select('[data-do="put"]', "table"); ok("a table on a slide", await until(f, () => !!document.querySelector("[data-slide] table")));
await (await f.$("[data-tools-row] label")).click({ offset: { x: 2, y: 2 } }); const [pick] = await Promise.all([p.waitForFileChooser(), f.select('[data-do="put"]', "picture")]); await pick.accept([pic]);
ok("a picture on a slide", await until(f, () => document.querySelector("[data-slide] img")?.naturalWidth === 10)); await shot("slide");
const deck = await raw(); ok("in its text", /Hello\n\n\| One \| Two \|[\s\S]*!\[red boat\]\(\/chat\/file\/[\w-]+\)\n\n---\n\n# Two/.test(deck), deck);
await finish();

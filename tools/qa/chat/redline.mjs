// Changes taken one by one, Word files with tracked changes, and files of
// other programs.
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7), dir = mkdtempSync(join(tmpdir(), "red-")), here = new URL("./files/", import.meta.url).pathname;
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/redline-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const doc = '[data-ec="doc"]', show = async t => { if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), t); await until(p, t => document.querySelector('[data-ec="doc"] h2')?.innerText === t, t); await wait(400); };
const src = async () => p.evaluate(async id => (await fetch(`/canvas/${id}/download`)).text(), await param(p, "a"));
const attach = async (...f) => { await (await p.$('[data-ec="composer"] input[type=file]')).uploadFile(...f); await wait(1200); };

const one = "# Rules\n\nThe crew meets on Monday at nine.\n\nBring a coat.\n\nLine A\n\nLine B\n\nLine C\n\nLine D\n\nLine E\n\nThe end.", two = one.replace("Monday", "Friday").replace("Bring a coat.\n\n", "").replace("The end.", "The end of it.");
await ask(p, `call write_document ${JSON.stringify({ name: "r" + word, title: "Rules " + word, kind: "markdown", content: one })}\nsay There.`); await ask(p, `call write_document ${JSON.stringify({ name: "r" + word, title: "Rules " + word, kind: "markdown", content: two })}\nsay There.`); await show("Rules " + word);
await click(p, "Changes", doc); await until(p, () => document.querySelectorAll('[data-ec="change"]').length > 1); const parts = () => p.$$eval('[data-ec="change"]', l => l.map(e => e.innerText));
ok("each change is by itself, word by word", (await parts()).length === 3 && await p.evaluate(() => [...document.querySelectorAll("[data-word]")].some(e => e.dataset.op === "-" && /Monday$/.test(e.textContent)) && [...document.querySelectorAll("[data-word]")].some(e => e.dataset.op === "+" && /Friday$/.test(e.textContent))), await parts());
ok("what is the same is left out", /lines the same/.test(await text(p, doc))); await axe(p, "changes"); await fits(p, "changes"); await shot("changes");
await p.click('[aria-label="Put back change 2 of 3"]'); await wait(200); await shot("putback"); await click(p, "Save with 1 of 3 put back", doc); await until(p, () => /3 of 3/.test(document.querySelector('[data-ec="doc"]').innerText)); await wait(300);
const s = await src(); ok("one is put back, the others stay", /Friday/.test(s) && /Bring a coat/.test(s) && /The end of it/.test(s), s);
await click(p, "Changes", doc); await until(p, () => !!document.querySelector(`[data-ec="doc"] select`)); await p.select(`${doc} select`, "1"); ok("compared with an older one", await until(p, () => document.querySelectorAll('[data-ec="change"]').length === 2), await parts());
await click(p, "Put them all back", doc); await click(p, "Save with 2 of 2 put back", doc); await until(p, () => /4 of 4/.test(document.querySelector('[data-ec="doc"]').innerText)); ok("all put back", (await src()).trim() === one);
const id = await param(p, "a"); ok("a Word file with the changes tracked", await p.evaluate(async id => { const r = await fetch(`/canvas/${id}/download?as=changes&from=2`); return r.ok && /wordprocessingml/.test(r.headers.get("content-type")) && (await r.arrayBuffer()).byteLength > 2000; }, id));
await click(p, "More for this canvas", doc); await wait(300); await click(p, "Download"); await wait(300); ok("it is in the menu", /Word, with the changes since version 3 tracked/.test(await text(p))); await p.keyboard.press("Escape"); await p.keyboard.press("Escape");

// --- a Word file with changes tracked in it
await p.goto(new URL("/chat", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(500);
await attach(here + "changes.docx"); await ask(p, `echo`); ok("Glimmer sees what was changed", /\[-Monday-\]\[\+Friday\+\]/.test(await text(p, '[data-ec="turn"]')), (await text(p, '[data-ec="turn"]')).slice(-600));
await ask(p, `call write_document ${JSON.stringify({ name: "w" + word, title: "Word " + word, file: "changes.docx", kind: "markdown", content: "" })}\nsay There.`); await show("Word " + word);
ok("it opens as two versions", /2 of 2/.test(await text(p, doc)) && /Friday/.test(await text(p, doc)), (await text(p, doc)).slice(0, 200)); await click(p, "Changes", doc); ok("with its changes to go through", await until(p, () => document.querySelectorAll('[data-ec="change"]').length >= 2), await parts());
await attach(here + "review.docx"); await ask(p, `call write_document ${JSON.stringify({ name: "v" + word, title: "Review " + word, file: "review.docx", kind: "markdown", content: "" })}\nsay There.`); await show("Review " + word);
ok("remarks come along", await until(p, () => /How clean\?/.test(document.body.innerText)), (await text(p, doc)).slice(0, 300)); await shot("review");
await ask(p, `call run_code ${JSON.stringify({ code: `reviewDOCX("changes.docx", {changes: {"The end": "x"}}, "out.docx")` })}\necho`); ok("words that aren't there are told", /aren't in the file/.test(await text(p, '[data-ec="turn"]')));

// --- files of other programs
const eml = join(dir, "mail.eml"), nb = join(dir, "catch.ipynb");
writeFileSync(eml, "From: Ana <ana@example.com>\r\nSubject: Boats\r\nContent-Type: text/plain\r\n\r\nWe sail at nine.\r\n"); writeFileSync(nb, JSON.stringify({ cells: [{ cell_type: "markdown", source: ["# Catch"] }, { cell_type: "code", source: "print(41+1)", outputs: [{ output_type: "stream", text: ["42\n"] }] }], metadata: {} }));
await p.goto(new URL("/chat", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(500);
await attach(eml, nb, here + "book.xls", here + "book.ods"); await until(p, () => document.querySelectorAll('[data-ec="attached"] a').length >= 4); await ask(p, `call run_code ${JSON.stringify({ code: `print(readXLSX("book.xls","Total")[0].Value, readXLSX("book.ods","Total")[0].Value)` })}\necho`); const said = await text(p, '[data-ec="turn"]');
ok("an old Excel file and an OpenDocument sheet are read", /404775 404775/.test(said), said.slice(-500)); ok("an e-mail and a notebook too", /We sail at nine/.test(said) && /print\(41\+1\)/.test(said), said.slice(0, 500));
await finish();

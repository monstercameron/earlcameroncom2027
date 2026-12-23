// Citing the owner's own files: the link in a reply, its card, and the place it opens.
import { writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, text, ask, axe, fits, finish, until, wait, phone } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7), last = '[data-ec="turn"]:last-of-type';
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/cited-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const dir = mkdtempSync(join(tmpdir(), "cited-")), notes = join(dir, `notes-${word}.md`);
writeFileSync(notes, "# Boiler\n\n" + Array.from({ length: 80 }, (_, i) => `Line ${i} says nothing much of interest at all.\n`).join("\n") + "\nThe boiler is serviced in March 2027 by the harbour office.\n\n" + "More of the same follows here.\n\n".repeat(30));
await (await p.$('[data-ec="composer"] input[type=file]')).uploadFile(notes); await until(p, w => document.querySelector('[data-ec="composer"]').innerText.includes(`notes-${w}`), word); await wait(300);
const md = "# Report\n\nThe harbour opened in 1911.\n\n" + "It was a quiet year with little to tell. ".repeat(180) + "\n\n## Ships\n\nIn 2026 the harbour took 412 ships. Seals are common on the outer wall.";
await ask(p, `call run_code ${JSON.stringify({ code: `writePDF("harbour-${word}.pdf", ${JSON.stringify(md)})` })}\nsay Made.`);
ok("there is a PDF", await until(p, w => document.body.innerText.includes(`harbour-${w}.pdf`), word));
const pages = await p.evaluate(async w => { const a = [...document.querySelectorAll('[data-ec="turn"] a')].find(a => a.textContent.includes(`harbour-${w}.pdf`)); return a.getAttribute("href"); }, word);
await ask(p, `say The harbour took 412 ships in 2026 [harbour-${word}.pdf, page 2]. The boiler gets its service in March 2027 [notes-${word}.md]. Not this [other.pdf, page 9].`);
const cite = t => p.evaluateHandle(t => [...document.querySelectorAll('[data-ec="turn"] a[data-file]')].filter(a => a.textContent.includes(t)).at(-1), t).then(h => h.asElement());
ok("files are cited as links", await until(p, () => document.querySelectorAll('[data-ec="turn"] a[data-file]').length === 2) && (await p.evaluate(e => e.getAttribute("href"), await cite("harbour"))) === pages + "#page=2", await text(p, last));
ok("a name nobody knows stays as it is", (await text(p, '[data-ec="turn"]')).includes("[other.pdf, page 9]")); await axe(p, "a reply that cites files"); await fits(p, "a reply that cites files");
if (!phone) { await (await cite("harbour")).evaluate(e => e.scrollIntoView({ block: "center" })); await (await cite("harbour")).hover(); ok("its card shows the passage", await until(p, () => /Page 2[^]*412 ships/.test(document.querySelector("#cite-card")?.innerText)), await text(p, "#cite-card")); await shot("card"); await p.mouse.move(5, 5); await wait(500); }
await (await cite("harbour")).evaluate(e => e.click());
ok("it opens the file at the page", await until(p, () => { const l = document.querySelector('[role="dialog"] li[data-here]'); return l?.dataset.page === "2" && /412 ships/.test(document.querySelector('[role="dialog"] blockquote')?.innerText); }), await text(p, '[role="dialog"]')); await wait(900);
ok("which is in sight", await p.evaluate(() => { const r = document.querySelector("li[data-here]").getBoundingClientRect(); return r.top < innerHeight && r.bottom > 0; })); await axe(p, "the cited page"); await shot("page"); await p.keyboard.press("Escape"); await wait(500);
await (await cite("notes")).evaluate(e => e.click()); await until(p, () => /March 2027/.test(document.querySelector('[role="dialog"] [data-ec="md"]')?.innerText)); await wait(600);
ok("a text opens at the passage, marked", await p.evaluate(() => { const r = [...(CSS.highlights.get("ec-place") || [])][0]; if (!r) return false; const b = r.getBoundingClientRect(); return r.toString().includes("March 2027") && b.top > 0 && b.bottom < innerHeight; })); await shot("text"); await p.keyboard.press("Escape");
await p.reload({ waitUntil: "domcontentloaded" }); ok("the links are there after a reload", await until(p, () => document.querySelectorAll('[data-ec="turn"] a[data-file]').length === 2));
await finish();

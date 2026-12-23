// What the other suites leave out: research, keeping a reply in a project,
// what a link leads to, how words are said, quiet hours, breaks, the look
// back at a month, and a backup and its return.
import { ok, open, click, find, has, text, ask, idle, axe, fits, finish, until, wait, phone, base, param, send } from "./lib.mjs";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const p = await open("/chat"); const id = Date.now().toString(36), dlg = '[role="dialog"], dialog[open]';
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/life-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const more = async () => { await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] button')].filter(b => /^more/i.test(b.ariaLabel || "")).at(-1)?.click()); await wait(350); };
const pick = async (label, v) => { const got = await p.evaluate((label, v) => { const s = [...document.querySelectorAll("select")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim() === label).at(-1); if (!s) return "none"; const o = [...s.options].find(o => o.text === v); if (!o) return [...s.options].map(o => o.text); s.value = o.value; s.dispatchEvent(new Event("change", { bubbles: true })); return true; }, label, v); if (got !== true) ok(`“${label}” offers “${v}”`, false, got); await wait(400); };
const isOn = name => p.evaluate(n => { const s = [...document.querySelectorAll('[role="switch"]')].find(x => (x.labels?.[0]?.innerText || x.ariaLabel || x.innerText || document.getElementById(x.getAttribute("aria-labelledby"))?.innerText || "").includes(n)); return s ? s.checked ?? s.ariaChecked === "true" : null; }, name);
const flip = name => p.evaluate(n => { const s = [...document.querySelectorAll('[role="switch"]')].find(x => (x.labels?.[0]?.innerText || x.ariaLabel || x.innerText || document.getElementById(x.getAttribute("aria-labelledby"))?.innerText || "").includes(n)); s?.scrollIntoView({ block: "center" }); s?.click(); return !!s; }, name);

// --- research
await click(p, "Options", '[data-ec="composer"]'); await click(p, "Deep research"); await p.keyboard.press("Escape"); await wait(200);
ok("research is on for this message", await has(p, "Deep research", '[data-ec="composer"]'));
await send(p, "pause 4\nwords 400"); ok("it says how far it is", await sees(/Researching for .*You can close this page/, '[data-ec="progress"]')); await shot("research"); await idle(p);
await until(p, () => !document.querySelector('[data-ec="live"]')); ok("a long answer is a report", await has(p, "Open as a report")); await axe(p, "research"); await click(p, "Open as a report"); await wait(1200);
ok("which opens as a document", !!await param(p, "a")); await fits(p, "a report"); await shot("report");

// --- a reply kept in a project
await go("/chat?view=projects"); if (!await has(p, "Create project")) await click(p, "New project"); await wait(300);
const nameBox = await p.evaluateHandle(() => [...document.querySelectorAll("input")].filter(x => x.checkVisibility() && /^name/i.test(x.labels?.[0]?.innerText || "")).at(-1)); if (nameBox.asElement()) { await nameBox.asElement().click(); await p.keyboard.type(`Harbour ${id}`); await p.keyboard.press("Enter"); } await wait(900);
if (!(await text(p)).includes(`Harbour ${id}`)) { for (const b of ["Create project", "Create", "Save project"]) if (await has(p, b)) { await click(p, b); break; } } ok("a project to keep it in", await sees(new RegExp(`Harbour ${id}`)), (await text(p)).slice(-600));
await go("/chat"); await ask(p, `say The tide table for ${id}, see [Go](https://go.dev/) for more.`); await more(); await click(p, "Save to a project"); await click(p, `Harbour ${id}`, dlg);
ok("a reply is kept in a project", await sees(new RegExp(`Saved as .* in Harbour ${id}`)), await text(p, '[role="status"]'));

// --- where a link goes
if (!phone) { await p.hover('[data-ec="turn"] [data-ec="md"] a[href^="https://go.dev"]'); ok("a link says where it goes", await until(p, () => /go\.dev/i.test(document.querySelector("#cite-card")?.innerText || "")), await text(p, "#cite-card")); await shot("link"); await p.mouse.move(5, 5); }

// --- settings
await go("/chat?view=settings"); const quiet = "No notifications at night", was = await isOn(quiet);
if (was) { await flip(quiet); await wait(600); } ok("quiet hours can be set", await flip(quiet) && await sees(/Saved\./) && await until(p, () => [...document.querySelectorAll('input[type="time"]')].filter(x => x.checkVisibility()).length === 2)); await shot("quiet");
await go("/chat?view=settings"); ok("and last", await isOn(quiet) === true); await flip(quiet); await wait(600); await go("/chat?view=settings"); ok("until they are off again", await isOn(quiet) === false);
const say = await p.evaluateHandle(() => [...document.querySelectorAll("textarea")].find(t => /How to say names/.test(t.labels?.[0]?.innerText || ""))); await say.asElement().click({ clickCount: 3 }); await p.keyboard.press("Backspace"); await say.asElement().type("Werks = verks"); await click(p, "Save how they're said"); ok("how a word is said", await sees(/Saved\./));
await p.evaluate(() => { window.said = []; const s = window.speechSynthesis; if (s) s.speak = u => window.said.push(u.text); }); 
await p.evaluate(() => { const a = document.createElement("a"); a.id = "x"; }); await go("/chat?view=settings"); ok("is kept", await p.evaluate(() => [...document.querySelectorAll("textarea")].some(t => t.value === "Werks = verks")));

// --- the look back
await click(p, "Sum up this month so far"); ok("a month is summed up in a chat", await until(p, () => !!new URLSearchParams(location.search).get("c")) && await sees(/\S/, '[data-ec="turn"]'), await text(p, '[role="alert"], [role="status"]')); await shot("recap");

// --- a break, with the minutes going by fast
await go("/chat?view=settings"); await pick("Remind me to take a break", "After half an hour");
const q = await p.browser().newPage(); await q.setViewport({ width: phone ? 390 : 1440, height: 900 }); await q.setCookie(...await p.cookies(base));
await q.evaluateOnNewDocument(() => { const t = window.setTimeout, now = performance.now.bind(performance); window.setTimeout = (f, ms, ...a) => t(f, ms / 100, ...a); performance.now = () => now() * 100; });
await q.goto(base + "/chat", { waitUntil: "domcontentloaded" }); ok("it suggests a break", await until(q, () => /A good moment for a break/.test(document.body.innerText)) || await until(q, () => /A good moment for a break/.test(document.body.innerText)) || await until(q, () => /A good moment for a break/.test(document.body.innerText))); await axe(q, "a break"); await click(q, "Thanks"); await q.close();
await go("/chat?view=settings"); await pick("Remind me to take a break", "Never");

// --- a backup and back
await go("/chat"); await ask(p, `say Backed up ${id}`); const chat = await param(p, "c");
const zip = await p.evaluate(async () => { const r = await fetch("/chat/backup.zip"), b = new Uint8Array(await r.arrayBuffer()); let s = ""; for (let i = 0; i < b.length; i += 30000) s += String.fromCharCode(...b.subarray(i, i + 30000)); return [r.status, btoa(s)]; });
ok("a backup is made", zip[0] === 200 && zip[1].startsWith("UEsD"), zip[0]); const file = join(mkdtempSync(join(tmpdir(), "ec-")), "backup.zip"); writeFileSync(file, Buffer.from(zip[1], "base64"));
await go("/chat?c=" + chat); await click(p, "Chat options", "header"); await click(p, "Delete"); await until(p, d => !!document.querySelector(d), "[role=alertdialog]"); await p.evaluate(d => [...document.querySelectorAll(d)].flatMap(x => [...x.querySelectorAll("button")]).find(b => /^Delete/.test(b.innerText))?.click(), "[role=alertdialog]"); await wait(1200);
p.removeAllListeners("console"); // opening it is a 404
await go("/chat?c=" + chat); ok("the chat is gone", !(await text(p, '[data-ec="turn"]')).includes(`Backed up ${id}`));
await go("/chat?view=settings"); const [c] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), (await find(p, "Import")).click()]); await c.accept([file]); ok("a backup is put back", await sees(/imported\./), await text(p, '[role="status"], [role="alert"]'));
await go("/chat?c=" + chat); ok("and the chat is there again", await sees(new RegExp(`Backed up ${id}`), '[data-ec="turn"]'));
await finish();

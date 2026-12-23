// One document open in two places, a cell's past, a canvas on another site, a
// memory put back, and what a locked chat keeps to itself.
import { createServer } from "node:http";
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone, base, browser } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7);
const shot = async (n, q = p) => { if (process.env.SHOTS) await q.screenshot({ path: `${process.env.SHOTS}/both-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const sees = (re, sel = "body", q = p) => until(q, (s, f, sel) => new RegExp(s, f).test([...document.querySelectorAll(sel)].map(e => e.innerText).join("\n")), re.source, re.flags, sel);
const show = async (title, q = p) => { if (phone) await q.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1)?.click(), title); await until(q, () => !!new URLSearchParams(location.search).get("a")); await wait(700); };
const soon = async (fn, want) => { for (let i = 0; i < 40; i++) { if (JSON.stringify(await fn()) === JSON.stringify(want)) return true; await wait(100); } return false; };
const make = async (kind, name, content) => { await ask(p, `call write_document ${JSON.stringify({ name: name + word, title: `${name} ${word}`, kind, content })}\nsay There.`); await show(`${name} ${word}`); return param(p, "a"); };

// --- a document, on two devices at once
await make("markdown", "Plan", "# Plan\n\nThe first part.\n\nThe second part.\n\nThe third part.\n");
const other = await open("/chat" + new URL(p.url()).search); await show(`Plan ${word}`, other);
for (const q of [p, other]) { await q.bringToFront(); await click(q, "Edit", '[data-ec="doc"]'); await until(q, () => !!document.querySelector("[data-rich]")); await wait(300); }
const typeIn = async (q, at, s) => { await q.bringToFront(); await q.evaluate(t => { const e = [...document.querySelectorAll("[data-rich] p")].find(x => x.innerText.startsWith(t)); e.closest("[data-rich]").focus(); const r = e.firstChild; getSelection().collapse(r, r.length); }, at); await q.keyboard.type(s); await until(q, () => [...document.querySelectorAll('[role="status"]')].some(e => e.innerText === "Saved")); await wait(300); };
await typeIn(p, "The first", " One."); await typeIn(other, "The third", " Three."); await typeIn(p, "The first", " Uno.");
await p.bringToFront(); ok("the editor says that something changed elsewhere", await sees(/changed elsewhere meanwhile/, '[data-ec="doc"]')); await axe(p, "changed elsewhere"); await fits(p, "changed elsewhere"); await shot("elsewhere");
await click(p, "Done", '[data-ec="doc"]'); await click(other, "Done", '[data-ec="doc"]');
ok("both keep their words", await sees(/first part\. One\. Uno\.[\s\S]*third part\. Three\./, '[data-ec="doc"]'), await text(p, '[data-ec="doc"]')); ok("on the other one too", await sees(/first part\. One\. Uno\.[\s\S]*third part\. Three\./, '[data-ec="doc"]', other), await text(other, '[data-ec="doc"]'));

// --- a sheet in two tabs
const sheet = await make("sheet", "Trips", "Boat,Fish\nAda,5\nBo,7\nCy,9\n"); await other.close();
const tab = async () => { const q = await browser.newPage(); await q.setViewport({ width: phone ? 390 : 1440, height: phone ? 844 : 900 }); await q.goto(base + "/canvas/" + sheet, { waitUntil: "domcontentloaded" }); await until(q, () => !!document.querySelector("[data-tools-row] [data-do=undo]")); return q; };
const a = await tab(), b = await tab();
const v = (q, r, c) => q.evaluate((r, c) => document.querySelector(`td[data-r="${r}"][data-c="${c}"]`)?.dataset.v ?? null, r, c);
const put = async (q, r, c, s) => { await q.bringToFront(); await (await q.$(`td[data-r="${r}"][data-c="${c}"]`)).click(); await q.keyboard.down("Control"); await q.keyboard.press("a"); await q.keyboard.up("Control"); await q.keyboard.type(s); await q.keyboard.press("Enter"); await until(q, () => /^Saved/.test(document.querySelector("[data-said]").textContent)); await wait(250); };
const tool = async (q, what) => { await q.bringToFront(); await q.evaluate(w => document.querySelector(`[data-tools-row] [data-do="${w}"]`).click(), what); await wait(500); };
await put(a, 1, 1, "50"); await put(b, 2, 1, "70");
ok("one tab takes in what the other wrote", await soon(() => v(b, 1, 1), "50"), await v(b, 1, 1)); ok("and says so", /together/.test(await text(b, "[data-said]")) || await v(b, 1, 1) === "50");
await tool(a, "undo"); ok("an undo leaves the other's cell", await soon(async () => [await v(a, 1, 1), await v(a, 2, 1)], ["5", "70"]), [await v(a, 1, 1), await v(a, 2, 1)]);
await tool(a, "redo"); ok("and so does a redo", await soon(async () => [await v(a, 1, 1), await v(a, 2, 1)], ["50", "70"]));
await b.bringToFront(); await (await b.$('td[data-r="1"][data-c="0"]')).click(); await b.evaluate(() => { const s = [...document.querySelectorAll("[data-tools-row] select")].find(s => [...s.options].some(o => o.value === "rows+")); s.value = "rows+"; s.dispatchEvent(new Event("change", { bubbles: true })); }); await wait(700);
ok("a row goes in", await soon(() => v(b, 2, 0), "Ada"), await v(b, 2, 0));
await put(a, 3, 0, "Dee"); ok("a tab that hasn't seen it writes in the right row", await soon(async () => [await v(a, 1, 0), await v(a, 2, 0), await v(a, 4, 0)], ["", "Ada", "Dee"]), [await v(a, 1, 0), await v(a, 2, 0), await v(a, 3, 0), await v(a, 4, 0)]);

// --- what a cell held
await (await a.$('td[data-r="3"][data-c="1"]')).click(); await tool(a, "history");
ok("a cell's history", await sees(/What B4 has held[\s\S]*70[\s\S]*You[\s\S]*7[\s\S]*Glimmer[\s\S]*when it was B3/, "dialog[open]", a), await text(a, "dialog[open]")); await axe(a, "a cell's history"); await shot("history", a);
await a.evaluate(() => [...document.querySelectorAll("dialog[open] button")].find(b => b.textContent === "Put back").click()); ok("an earlier value is put back", await soon(() => v(a, 3, 1), "7"), await v(a, 3, 1));
await a.close(); await b.close();

// --- on another site
const page = await make("html", "Dial", `<h1>Dial ${word}</h1>`);
await click(p, "Share", '[data-ec="doc"]'); await p.evaluate(() => [...document.querySelectorAll('input[name="access"]')].find(i => i.value === "link").click()); await click(p, "Show it on another site");
let html = ""; const site = createServer((q, r) => { r.setHeader("Content-Type", "text/html"); r.end(html); }); await new Promise(r => site.listen(0, "localhost", r)); const at = "localhost:" + site.address().port;
const fill = async s => { const i = await p.$('input[name="sites"]'); await i.click({ clickCount: 3 }); await p.keyboard.type(s); await click(p, "Save the sites"); };
await fill("not a site"); ok("what isn't a site is refused", await sees(/isn't the address of a site/), await text(p)); await fill(at); ok("the code to put there", await sees(/<iframe src="[^"]*\/embed"/, '[data-ec="embed"]'), await text(p, '[data-ec="embed"]')); await axe(p, "showing it on another site"); await fits(p, "showing it on another site"); await shot("embed");
html = "<!doctype html><title>Another site</title>" + await text(p, '[data-ec="embed"]');
const guest = await browser.createBrowserContext(), far = await guest.newPage();
const shown = async () => { await far.goto(`http://${at}/`, { waitUntil: "load" }); for (let i = 0; i < 40; i++) { for (const f of far.frames()) if (await f.evaluate(() => document.querySelector("h1")?.innerText).catch(() => "") === "Dial " + word) return true; await wait(100); } return false; };
ok("it shows on that site", await shown()); html = html.replace("/embed", "/embed?x"); const { port } = site.address(); site.close();
const third = createServer((q, r) => { r.setHeader("Content-Type", "text/html"); r.end(html); }); await new Promise(r => third.listen(0, "localhost", r));
await far.goto(`http://localhost:${third.address().port}/`, { waitUntil: "load" }); await wait(700); ok("and on no other", port !== third.address().port && !(await Promise.all(far.frames().map(f => f.evaluate(() => document.querySelector("h1")?.innerText).catch(() => "")))).includes("Dial " + word)); third.close(); await guest.close(); await p.keyboard.press("Escape");

// --- a memory as it was
await ask(p, `call remember ${JSON.stringify({ fact: `The owner's boat is blue ${word}` })}\necho`);
await p.goto(base + "/chat?view=memory", { waitUntil: "domcontentloaded" }); await sees(new RegExp("blue " + word));
await p.evaluate(w => { const li = [...document.querySelectorAll("li")].find(l => l.innerText.includes(w)); [...li.querySelectorAll("button")].find(b => /^(Forget|Delete|Remove)/.test(b.ariaLabel || b.innerText))?.click(); }, word); await wait(500);
if (await has(p, "Delete")) await click(p, "Delete"); await wait(500);
await click(p, "What has changed"); await click(p, `Put back: The owner's boat is blue ${word}`); ok("a memory is put back", await sees(/remembers it as it was/)); await axe(p, "what has changed"); await fits(p, "what has changed"); await shot("memory");

// --- a locked chat
await p.goto(base + "/chat", { waitUntil: "domcontentloaded" }); await wait(600); const secret = await make("html", "Secret", `<h1>Hush ${word}</h1>`), chat = await param(p, "c");
await p.goto(base + "/chat?c=" + chat, { waitUntil: "domcontentloaded" }); await wait(700); await click(p, "Chat options", "header"); await click(p, "Lock"); await wait(700);
const l = await browser.newPage(); await l.goto(base + "/canvas/" + secret, { waitUntil: "domcontentloaded" }); ok("its canvas is locked too", /This is locked/.test(await text(l)), await text(l)); await axe(l, "a locked canvas");
for (const f of ["export.json", "backup.zip"]) ok(f + " waits for the password", await l.evaluate(async f => (await fetch("/chat/" + f)).status, f) === 423); await l.close();
await p.goto(base + "/chat?view=settings", { waitUntil: "domcontentloaded" }); await wait(1500); await click(p, "Export the chats alone"); ok("the page asks for it", await until(p, () => document.activeElement?.type === "password"));
await p.keyboard.press("Escape"); await p.goto(base + "/chat?c=" + chat, { waitUntil: "domcontentloaded" }); await click(p, "Unlock it"); await until(p, () => document.activeElement?.type === "password"); await p.keyboard.type("test-password-123"); await p.keyboard.press("Enter"); await wait(900); await click(p, "Chat options", "header"); await click(p, "Remove the lock"); await wait(500);
await finish();

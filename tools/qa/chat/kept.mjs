// What the owner types into a sheet or a document stays theirs: through a lost
// connection, a closed tab, and rows that move in another one meanwhile.
import { ok, open, click, text, ask, axe, finish, until, wait, param, phone, base, browser } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7);
const shot = async (n, q = p) => { if (process.env.SHOTS) await q.screenshot({ path: `${process.env.SHOTS}/kept-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const sees = (re, sel = "body", q = p) => until(q, (s, f, sel) => new RegExp(s, f).test([...document.querySelectorAll(sel)].map(e => e.innerText).join("\n")), re.source, re.flags, sel);
const show = async (title, q = p) => { if (phone) await q.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1)?.click(), title); await until(q, () => !!new URLSearchParams(location.search).get("a")); await wait(700); };
const make = async (kind, name, content) => { await ask(p, `call write_document ${JSON.stringify({ name: name + word, title: `${name} ${word}`, kind, content })}\nsay There.`); await show(`${name} ${word}`); return param(p, "a"); };
const soon = async (fn, want) => { for (let i = 0; i < 80; i++) { if (JSON.stringify(await fn()) === JSON.stringify(want)) return true; await wait(100); } return false; };

// --- a sheet
const sheet = await make("sheet", "Crew", "Boat,Fish\nAda,5\nBo,7\nCy,9\n");
const tab = async () => { const q = await browser.newPage(); await q.setViewport({ width: phone ? 390 : 1440, height: phone ? 844 : 900 }); await q.goto(base + "/canvas/" + sheet, { waitUntil: "domcontentloaded" }); await until(q, () => !!document.querySelector("[data-tools-row] [data-do=undo]")); return q; };
const col = (q, c) => q.evaluate(c => [...document.querySelectorAll(`td[data-c="${c}"]`)].map(t => t.dataset.v ?? "").filter((v, i, l) => l.slice(i).some(Boolean)), c);
const at = async (q, r, c) => { await q.bringToFront(); await (await q.$(`td[data-r="${r}"][data-c="${c}"]`)).click(); };
const write = async (q, s) => { await q.keyboard.down("Control"); await q.keyboard.press("a"); await q.keyboard.up("Control"); await q.keyboard.type(s); };
const put = async (q, r, c, s) => { await at(q, r, c); await write(q, s); await q.keyboard.press("Enter"); await wait(200); };
const saved = q => until(q, () => /^Saved/.test(document.querySelector("[data-said]").textContent));
const above = async (q, r) => { await at(q, r, 0); await q.evaluate(() => { const s = [...document.querySelectorAll("[data-tools-row] select")].find(s => [...s.options].some(o => o.value === "rows+")); s.value = "rows+"; s.dispatchEvent(new Event("change", { bubbles: true })); }); await saved(q); await wait(400); };
let off = false; const cut = async q => { await q.setRequestInterception(true); q.on("request", r => off && r.method() === "POST" ? r.abort("internetdisconnected") : r.continue()); return q; };
let a = await cut(await tab()); const b = await tab();

await a.bringToFront(); off = true; await put(a, 3, 1, "90"); await put(a, 1, 1, "50");
ok("it says that nothing is saved yet", await until(a, () => /Not saved yet/.test(document.querySelector("[data-said]").textContent)), await text(a, "[data-said]"));
await above(b, 1); await above(b, 1); ok("two rows go in elsewhere", await soon(() => col(b, 0), ["Boat", "", "", "Ada", "Bo", "Cy"]), await col(b, 0));
await at(a, 2, 0); await write(a, "Bob"); off = false; await a.evaluate(() => dispatchEvent(new Event("online"))); await saved(a);
ok("what waited goes where it belongs", await soon(() => col(a, 1), ["Fish", "", "", "50", "7", "90"]), await col(a, 1));
ok("the cell being typed in has moved along", await a.evaluate(() => { const e = document.activeElement; return e.dataset.r === "4" && e.dataset.c === "0" && e.textContent === "Bob"; }), await a.evaluate(() => document.activeElement.outerHTML.slice(0, 200))); await shot("moved", a);
await a.keyboard.press("Enter"); await wait(300); await saved(a); ok("and is saved there", await soon(() => col(a, 0), ["Boat", "", "", "Ada", "Bob", "Cy"]), await col(a, 0));

// Closed before the server could be reached.
off = true; await put(a, 5, 0, "Cyd"); await put(a, 5, 1, "=B4+B5"); await wait(300); await a.close(); await b.bringToFront(); await above(b, 1);
off = false; a = await tab(); await until(a, () => !document.querySelector('td[data-v="Bo"]') && !!document.querySelector('td[data-v="Cyd"]')); ok("changes outlive a closed tab", await soon(() => col(a, 0), ["Boat", "", "", "", "Ada", "Bob", "Cyd"]), await col(a, 0));
ok("a formula among them still means the same cells", await soon(async () => (await col(a, 1)).at(-1), "57"), await col(a, 1));
ok("nothing stays behind in the browser", await soon(() => a.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith("edits ")).length), 0));
await a.reload({ waitUntil: "domcontentloaded" }); await until(a, () => !!document.querySelector("[data-tools-row]")); ok("and they come only once", JSON.stringify(await col(a, 0)) === JSON.stringify(["Boat", "", "", "", "Ada", "Bob", "Cyd"]), await col(a, 0));
await axe(a, "a sheet");

// Typing on while the rows are put in order.
await cut(a); await at(a, 4, 1); off = true; await a.evaluate(() => { const s = [...document.querySelectorAll("[data-tools-row] select")].find(s => [...s.options].some(o => o.value === "sort")) || document.querySelector('[data-do="sort"]'); if (s.tagName === "SELECT") { s.value = [...s.options].find(o => /sort/.test(o.value) || /Z to A|Largest/i.test(o.text)).value; s.dispatchEvent(new Event("change", { bubbles: true })); } else s.click(); }); await wait(200);
await at(a, 4, 1); await write(a, "51"); const beside = await a.evaluate(() => document.querySelector('td[data-r="4"][data-c="0"]').dataset.v);
off = false; await a.evaluate(() => dispatchEvent(new Event("online"))); await saved(a); await a.keyboard.press("Enter"); await wait(300); await saved(a);
ok("what is typed stays beside its name", await soon(() => a.evaluate(n => { const td = [...document.querySelectorAll('td[data-c="0"]')].find(t => t.dataset.v === n); return td && document.querySelector(`td[data-r="${td.dataset.r}"][data-c="1"]`).dataset.v; }, beside), "51"), [beside, await col(a, 0), await col(a, 1)]); await shot("sorted", a);
await a.close(); await b.close();

// --- a document whose save never ends
await p.bringToFront(); await make("markdown", "Log", "# Log\n\nMonday was calm.\n\nTuesday was rough.\n"); const there = p.url();
await click(p, "Edit", '[data-ec="doc"]'); await until(p, () => !!document.querySelector("[data-rich]")); await wait(400);
await cut(p); off = true;
await p.evaluate(() => { const e = [...document.querySelectorAll("[data-rich] p")].find(x => x.innerText.startsWith("Monday")); e.closest("[data-rich]").focus(); const r = e.firstChild; getSelection().collapse(r, r.length); });
await p.keyboard.type(" We fished."); await wait(1800); off = false;
const q = await open(there.slice(base.length)); await p.close(); await show(`Log ${word}`, q);
if (!/We fished/.test(await text(q, '[data-ec="doc"]'))) { ok("it says that something wasn't saved", await sees(/You changed this and it wasn't saved/, '[data-ec="doc"]', q)); await shot("draft", q); await axe(q, "a kept draft"); await click(q, "Save it now", '[data-ec="doc"]'); }
ok("the words are there when it is opened again", await sees(/Monday was calm\. We fished\./, '[data-ec="doc"]', q), await text(q, '[data-ec="doc"]'));

// From the page to its Markdown, and nothing twice.
await click(q, "Edit", '[data-ec="doc"]'); await until(q, () => !!document.querySelector("[data-rich]")); await wait(400);
await q.evaluate(() => { const e = [...document.querySelectorAll("[data-rich] p")].at(-1); e.closest("[data-rich]").focus(); const r = e.firstChild; getSelection().collapse(r, r.length); }); await q.keyboard.type(" Buy tikcets."); await wait(1700);
await click(q, "As Markdown", '[data-ec="doc"]'); ok("the Markdown has what was typed", await until(q, () => /Buy tikcets/.test(document.querySelector('[data-ec="doc"] textarea')?.value)));
await q.focus('[data-ec="doc"] textarea'); await q.evaluate(() => { const t = document.querySelector('[data-ec="doc"] textarea'), i = t.value.indexOf("tikcets"); t.setSelectionRange(i, i + 7); document.execCommand("insertText", false, "tickets"); }); await wait(200);
await click(q, "Save as a new version", '[data-ec="doc"]'); ok("a word put right there isn't there twice", await sees(/Tuesday was rough\. Buy tickets\.$/, '[data-ec="doc"] [data-ec="md"]', q) && !/tikcets/.test(await text(q, '[data-ec="doc"]')), await text(q, '[data-ec="doc"]'));

// --- a task that answers where it was asked for
await q.goto(base + "/chat", { waitUntil: "domcontentloaded" }); await wait(1500);
await ask(q, `call save_task ${JSON.stringify({ title: "Tides " + word, prompt: "say High at noon " + word, every: "day", at: "08:00", here: true })}\nsay I'll come back.`); const chat = await param(q, "c");
await q.goto(base + "/chat?view=tasks", { waitUntil: "domcontentloaded" }); await sees(new RegExp("Tides " + word), "body", q); await shot("task", q);
await q.evaluate(w => { const row = [...document.querySelectorAll("button")].filter(b => /^Run/.test(b.ariaLabel || b.innerText) && (b.closest("li, article, section")?.innerText || "").includes(w)); row[0]?.click(); }, word); await wait(1500);
await q.goto(base + "/chat?c=" + chat, { waitUntil: "domcontentloaded" }); ok("its answer comes to the same chat", await sees(new RegExp("High at noon " + word), '[data-ec="turn"]', q), (await text(q, '[data-ec="turn"]')).slice(-400));
await q.goto(base + "/chat?view=tasks", { waitUntil: "domcontentloaded" }); await wait(1200);
const mine = `section[aria-label="Tides ${word}"]`; await click(q, "Change", mine); await click(q, "Delete", mine); await wait(200); await click(q, "Delete", mine); ok("the task is deleted", await until(q, s => !document.querySelector(s), mine));
await finish();

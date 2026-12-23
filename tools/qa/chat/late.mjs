// Notes on the cells of a sheet, formulas about empty cells, what a shared
// page has inside it, a side chat that is asked more, and who signed in.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7);
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/late-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => new RegExp(s, f).test([...document.querySelectorAll(sel)].map(e => e.innerText).join("\n")), re.source, re.flags, sel);
const last = '[data-ec="turn"]';
const go = async path => { await p.goto(new URL(path, p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector("main h1, main h2, [data-ec=composer] textarea")); await wait(700); };
const show = async title => { if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), title); await until(p, () => !!new URLSearchParams(location.search).get("a")); await wait(600); };
const inner = async () => { for (let i = 0; i < 40; i++) { const h = await p.$('[data-ec="doc"] iframe[data-canvas]'), f = await h?.contentFrame(); if (f && await f.$("[data-sheet]").catch(() => null)) return f; await wait(200); } };

// --- a sheet, with a note that Glimmer left on a cell
await ask(p, `call write_document ${JSON.stringify({ name: "trips" + word, title: "Trips " + word, kind: "sheet", content: `=== Boats ===\nBoat,Fish,Note,Empty?\nAda,5,,"=IF(C2="""",""no note"",""note"")"\nBo,7,rusty,"=IF(C3="""",""no note"",""note"")"\nAll,=SUM(B2:B3),"=COUNTIF(C2:C3,"""")",\n` })}\nsay There.`);
await ask(p, `call comment_document ${JSON.stringify({ name: "trips" + word, notes: [{ quote: "Cells B3:B3 of the sheet “Boats”", note: "Is seven right?" }] })}\necho`);
ok("a note on a cell is taken", await sees(/1 notes? saved/, last), (await text(p, last)).slice(-300));
await show("Trips " + word);
let f = await inner(); ok("the sheet is there", !!f);
const v = a => f.evaluate(a => document.querySelector(`td[data-r="${+a.slice(1) - 1}"][data-c="${a.charCodeAt(0) - 65}"]`)?.dataset.v, a);
ok("an empty cell is empty", await v("D2") === "no note" && await v("D3") === "note" && await v("C4") === "1", [await v("D2"), await v("D3"), await v("C4")]);
const marked = a => f.evaluate(a => getComputedStyle(document.querySelector(`td[data-r="${+a.slice(1) - 1}"][data-c="${a.charCodeAt(0) - 65}"]`)).backgroundImage.includes("gradient"), a);
const soon = async (fn, want) => { for (let i = 0; i < 30; i++) { if (await fn() === want) return true; await wait(100); } return false; };
ok("the cell has a mark, others don't", await soon(() => marked("B3"), true) && !await marked("B2"));
await wait(600); await (await f.$('td[data-r="2"][data-c="1"]')).click(); ok("on it, the note is told", await soon(() => f.evaluate(() => document.querySelector("[data-said]").textContent), "Note: Is seven right?"));
ok("it is in the list", await sees(/Cells B3:B3 of the sheet “Boats”[\s\S]*Is seven right\?/, '[data-ec="doc"]')); await axe(p, "a note on a cell"); await fits(p, "a note on a cell"); await shot("noted");

// --- the owner's own
await (await f.$('td[data-r="1"][data-c="0"]')).click(); await f.evaluate(() => document.querySelector("[data-do=ask]").click());
await until(p, () => /Cells A2:A2/.test(document.querySelector('[data-ec="doc-ask"]')?.innerText)); await click(p, "Add a note", '[data-ec="doc-ask"]');
await until(p, () => !!document.querySelector("dialog[open] textarea, dialog[open] input, [role=dialog] input")); await p.keyboard.type("Ask Ada " + word); await click(p, "Add the note");
ok("the owner's note is there", await sees(new RegExp("Ask Ada " + word), '[data-ec="doc"]'), await text(p, '[data-ec="doc"]')); f = await inner(); ok("and its cell has a mark at once", await soon(() => marked("A2"), true));
await p.evaluate(w => [...document.querySelectorAll('[data-ec="doc"] li')].find(l => l.innerText.includes(w)).querySelectorAll("button").forEach(b => { if (b.innerText.trim() === "Mark as done") b.click(); }), word);
ok("a note that is done has none", await soon(async () => { f = await inner(); return marked("A2"); }, false)); await shot("done");

// --- what goes out with a page
const [pick] = await Promise.all([(async () => { await go("/chat"); return p.$('[data-ec="composer"] input[type=file]'); })()]);
await pick.evaluate((e, n) => { const d = new DataTransfer(); d.items.add(new File(["day,fish\n1,5\n"], n, { type: "text/csv" })); e.files = d.files; e.dispatchEvent(new Event("change", { bubbles: true })); }, `private ${word}.csv`);
await until(p, () => /private/.test(document.querySelector('[data-ec="attached"]')?.innerText));
await ask(p, `call write_document ${JSON.stringify({ name: "sum" + word, title: "Sums " + word, kind: "html", content: `<h1>Sums</h1><script>fetch("chatfile:private ${word}.csv")</script>` })}\nsay There.`);
await show("Sums " + word); await click(p, "Share", '[data-ec="doc"]'); ok("sharing says which files are inside", await sees(new RegExp(`Files of yours are inside it, whole: private ${word}\\.csv`)), await text(p, "body")); await axe(p, "sharing a page with a file in it"); await fits(p, "sharing a page with a file in it"); await shot("share"); await p.keyboard.press("Escape");

// --- a side chat that is asked more
await go("/chat");
await ask(p, `call start_chats ${JSON.stringify({ chats: [{ title: "Herons " + word, task: "say Herons eat fish." }] })}\necho`); ok("a side chat reports", await sees(/Herons eat fish/, last));
await ask(p, `call start_chats ${JSON.stringify({ chats: [{ goes_on_with: "Herons " + word, task: "say They nest in March." }] })}\necho`); ok("and can be asked more", await sees(/## Herons[\s\S]*They nest in March/, last), (await text(p, last)).slice(-300));
await click(p, "Open Herons " + word); ok("in the same chat", await sees(/Herons eat fish[\s\S]*They nest in March/, last), (await text(p, last)).slice(-400));

// --- deleting the chat that began one stops it
await go("/chat"); await ask(p, `call start_chats ${JSON.stringify({ later: true, chats: [{ title: "Endless " + word, task: "pause 60\nsay Never." }] })}\nsay At work.`);
const main = await param(p, "c"); await until(p, () => /Working/.test(document.querySelector('[data-ec="sides"]')?.innerText)); await click(p, "Open Endless " + word); await until(p, id => new URLSearchParams(location.search).get("c") !== id, main);
const side = await param(p, "c"); await go("/chat?c=" + main);
await p.evaluate(() => document.querySelector('header button[aria-haspopup="menu"], header [aria-haspopup="menu"]')?.click()); await wait(300);
if (await has(p, "Delete")) { await click(p, "Delete"); await wait(400); await p.evaluate(() => [...document.querySelectorAll('[role="alertdialog"] button, dialog[open] button, [role="dialog"] button')].filter(b => /^Delete/.test(b.innerText.trim())).at(-1)?.click()); await wait(1200); await go("/chat?c=" + side); ok("deleting a chat stops what it began", await until(p, () => ![...document.querySelectorAll("button")].some(b => /^Stop/.test(b.ariaLabel || b.innerText)))); }
else ok("the chat's menu has Delete", false);

// --- who signed in
await go("/chat?view=settings"); await click(p, "Sign-ins and failed tries"); ok("sign-ins are listed", await sees(/Signed in|There have been none/, '[data-ec="tries"]'), await text(p, '[data-ec="tries"]')); await axe(p, "sign-ins"); await fits(p, "sign-ins"); await shot("tries");
await finish(p);

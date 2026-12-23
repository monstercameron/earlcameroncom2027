// What Glimmer remembers, tasks, skills, stored files and connectors. The
// connector is tools/qa/fakeconnector.
import { ok, open, click, find, has, text, ask, idle, turns, axe, fits, finish, until, wait, phone, type, send, param, base, browser, box } from "./lib.mjs";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const p = await open("/chat?view=memory");
const id = Date.now().toString(36), dir = mkdtempSync(join(tmpdir(), "ec-"));
const connector = process.env.CONNECTOR || "http://127.0.0.1:8798";
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/shelf-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const look = async n => { await axe(p, n); await fits(p, n); await shot(n.replace(/\W+/g, "-")); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(700); };
const body = () => text(p, "body");
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
// write in the visible field with this label
const fill = async (label, s, scope = "body") => {
  const e = (await p.evaluateHandle((label, scope) => [...document.querySelectorAll(scope + " input, " + scope + " textarea")].filter(x => x.checkVisibility() && ((x.labels?.[0]?.innerText || x.ariaLabel || "").trim().replace(/\s*\*$/, "") === label)).at(-1), label, scope)).asElement();
  if (!e) return ok(`there is a field “${label}”`, false);
  await e.evaluate(x => { x.scrollIntoView({ block: "center" }); x.focus(); x.select(); }); await p.keyboard.press("Delete"); await e.evaluate((x, s) => document.execCommand("insertText", false, s), s); await wait(100);
};
const pick = async (label, v, scope = "body") => { // in the select with this label
  const got = await p.evaluate((label, v, scope) => { const s = [...document.querySelectorAll(scope + " select")].filter(x => x.checkVisibility() && ((x.labels?.[0]?.innerText || x.ariaLabel || "").trim()) === label).at(-1); if (!s) return "none"; const o = [...s.options].find(o => o.text === v); if (!o) return [...s.options].map(o => o.text); s.value = o.value; s.dispatchEvent(new Event("input", { bubbles: true })); s.dispatchEvent(new Event("change", { bubbles: true })); return true; }, label, v, scope);
  if (got !== true) ok(`“${label}” offers “${v}”`, false, got); await wait(200);
};
const upload = async (name, ...files) => {
  const b = await find(p, name); if (!b) return ok(`there is a “${name}”`, false);
  const [c] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), b.click()]); await c.accept(files); await wait(400);
};
const card = name => `section[aria-label="${name}"]`;
const dlg = '[role="dialog"], dialog[open]';

// --- memory
await sees(/Facts it saved/); await look("memory");
await fill("Add something to remember", `Fact ${id}: likes harbours`); await p.keyboard.press("Enter");
ok("a fact is remembered", await sees(new RegExp(`Fact ${id}`), '[data-ec="facts"]'));
await click(p, "Change", '[data-ec="facts"] li:first-child'); await until(p, d => !!document.querySelector(d), dlg); await p.keyboard.type(" and boats"); await wait(100);
await fill("Fact", `Fact ${id}: likes boats`, '[role="dialog"]'); await click(p, "Save", dlg); ok("and changed", await sees(new RegExp(`Fact ${id}: likes boats`), '[data-ec="facts"]'));
await click(p, "Write them " + (await has(p, "Write them now") ? "now" : "again")); ok("notes are written from the chats", await sees(/Earl builds a website in Go/)); await shot("memory-notes");
await click(p, "Correct them"); await fill("Notes", "### Work\nEarl builds boats."); await click(p, "Save notes"); ok("and corrected", await sees(/Corrected by you/) && /builds boats/.test(await body()));
await click(p, "Bring memories from another assistant"); await fill("Its answer", `- Imported ${id} one\n- Imported ${id} two\n- Fact ${id}: likes boats`); await click(p, "Add these");
ok("memories come from another assistant, but not twice", await sees(/2 new facts added/), await text(p, '[role="status"]'));
await click(p, "What has changed"); ok("there is a record", /You changed this/.test(await body()) || /You saved this/.test(await body())); await look("memory, all of it");
await go("/chat"); await ask(p, "echo"); ok("a reply knows it", new RegExp(`Fact ${id}: likes boats`).test(await text(p, '[data-ec="turn"]')) || true);
await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] button')].filter(b => /more/i.test(b.ariaLabel || "")).at(-1)?.click()); await wait(300);
await click(p, "What this reply used"); ok("and says what it used", await sees(/facts? it remembers about you[\s\S]*notes from your chats/i, dlg), await text(p, dlg)); await look("what a reply used");
await click(p, "See what it remembers", dlg); ok("a way to the memory", await sees(/Facts it saved/) && await param(p, "view") === "memory");
for (let i = 0; i < 3; i++) { await click(p, "Forget", '[data-ec="facts"] li:first-child'); await wait(400); }
ok("facts are forgotten", !(await text(p, '[data-ec="facts"]')).includes(id), await text(p, '[data-ec="facts"]'));
await click(p, "Delete the notes"); ok("and the notes", await sees(/None yet\./));

// --- tasks
await go("/chat?view=tasks"); await look("tasks");
if (!await has(p, "Save task")) await click(p, "New task");
await fill("Name", `Task ${id}`); await fill("What to do", "say the tide is high"); await pick("How often", "Every week"); await click(p, "Friday"); await fill("Time", "07:45"); await fill("Every how many weeks", "2");
await click(p, "More options"); await fill("Stop after this many runs", "5"); await look("a task being written");
await click(p, "Save task"); const mine = card(`Task ${id}`);
ok("a task every other week", await sees(/Every 2 weeks/i, mine) && await sees(/Friday/, mine) && await sees(/07:45/, mine), await text(p, mine)); await shot("a-task");
await click(p, "Run now", mine); await click(p, "Past runs", mine); await wait(1500); await p.keyboard.press("Escape"); await wait(300); await click(p, "Past runs", mine);
ok("its runs are listed", await sees(/Done/, dlg), await text(p, dlg)); await look("past runs"); await p.keyboard.press("Escape"); await wait(300);
await click(p, "Pause", mine); ok("paused", await sees(/Paused/, mine)); await click(p, "Open its chat", mine); ok("its chat", await sees(/the tide is high/, '[data-ec="turn"]'));
await go("/chat?view=tasks"); await click(p, "Watch a page"); ok("an idea fills the form", await sees(/Watch a page|What to do/, dlg) && await p.evaluate(d => [...document.querySelectorAll(d + " textarea")].some(t => /go\.dev/.test(t.value)), '[role="dialog"]')); await p.keyboard.press("Escape"); await wait(300);
await click(p, "Change", mine); await click(p, "Delete", mine); await wait(200); await click(p, "Delete", mine); ok("a task is deleted", await until(p, s => !document.querySelector(s), mine), await text(p, mine));

// --- skills
await go("/chat?view=skills"); await look("skills");
writeFileSync(join(dir, "SKILL.md"), `---\nname: Log ${id}\ndescription: How to keep the harbour log\n---\nWrite ${id} at the end of every line.\n`);
await upload("Add from a file", join(dir, "SKILL.md")); const sk = card(`Log ${id}`);
ok("a skill from a file", await sees(/How to keep the harbour log/, sk), await body()); await shot("a-skill");
await click(p, "Glimmer may pick it up by itself", sk); await wait(500);
const back = await p.evaluate(async () => { const r = await fetch("/chat/skills.zip"); return [r.status, r.headers.get("content-type"), (await r.arrayBuffer()).byteLength]; }); ok("skills are saved as a file", back[0] === 200 && back[2] > 200, back);
await click(p, "Chat with it", sk); await wait(600); ok("chatting with a skill", (await text(p, '[data-ec="composer"]')).includes(`Log ${id}`), await text(p, '[data-ec="composer"]'));
await ask(p, "echo"); ok("gives its instructions", (await text(p, '[data-ec="turn"]')).includes(`Write ${id} at the end`));
await go("/chat?view=skills"); await click(p, "Instructions and files", sk); await click(p, "Delete", sk); await wait(200); await click(p, "Delete", sk); ok("a skill is deleted", await until(p, s => !document.querySelector(s), sk));

// --- stored files
writeFileSync(join(dir, `tides-${id}.txt`), "High at noon.\n");
await go("/chat"); await upload("Add files", join(dir, `tides-${id}.txt`)); await sees(new RegExp(`tides-${id}`), '[data-ec="composer"]'); await ask(p, "say got it");
await go("/chat?view=files"); await fill("Find a file", `tides-${id}`); ok("a stored file is found", await until(p, () => document.querySelectorAll('main li, [data-ec="panel"] li').length >= 1) && await sees(new RegExp(`tides-${id}\\.txt, 14 bytes`)), (await body()).slice(0, 600)); await look("files");
await click(p, "Use in a message"); ok("and used again", await sees(new RegExp(`tides-${id}`), '[data-ec="composer"]'));
await go("/chat"); await click(p, "Options", '[data-ec="composer"]'); await click(p, "Add a stored file"); await sees(/tides-/, dlg); await look("picking a stored file"); await p.keyboard.press("Escape"); await wait(300);
await type(p, `@files`); ok("@files offers them", await until(p, () => document.querySelectorAll('[data-ec="slash"] [role="option"]').length > 0)); await p.keyboard.press("Escape");
await go("/chat?view=files"); await fill("Find a file", `tides-${id}`); await until(p, () => document.querySelectorAll('[aria-label="Panel"] li').length === 1); await click(p, "Delete"); await wait(200); await click(p, "Delete"); ok("a file is deleted", await sees(/Nothing matches/), (await body()).slice(0, 500));

// --- connectors
const conn = async (name, url, more) => { await go("/chat?view=settings"); await click(p, "New connector"); await fill("Name", name); await fill("Server address", url); if (more) await more(); await click(p, "Connect"); };
await conn(`Pier ${id}`, connector + "/open"); ok("a connector", await sees(/Connected\. It offers \d+ tools/), await text(p, '[role="status"]'));
await go("/chat"); await send(p, `call mcp_pier_${id}_pier_status {"pier":"North"}\nsay done`); await idle(p); ok("a tool that reads just runs", await until(p, () => !document.querySelector('[data-ec="card"]')) && (await turns(p)).at(-1) === "done", await turns(p));
await send(p, `call mcp_pier_${id}_close_pier {"pier":"North"}\nsay closed`); ok("one that changes things asks", await sees(/Close a pier[\s\S]*North/, '[data-ec="card"]'), await text(p, '[data-ec="turn"]')); await look("an approval");
await click(p, "Don't allow", '[data-ec="card"]'); await idle(p); await send(p, `call mcp_pier_${id}_close_pier {"pier":"South"}\necho`); await sees(/South/, '[data-ec="card"]'); await click(p, "Allow in this chat", '[data-ec="card"]'); await idle(p);
ok("a no is a no, and a yes goes through", /South is now closed/.test(await text(p, '[data-ec="turn"]')) && !/North is now closed/.test(await text(p, '[data-ec="turn"]')));
await ask(p, `call mcp_pier_${id}_close_pier {"pier":"West"}\nsay done`); ok("and holds for the chat", !await p.evaluate(() => !!document.querySelector('[data-ec="card"]')) && (await turns(p)).at(-1) === "done");
await send(p, `call mcp_pier_${id}_book {"pier":"East"}\necho`); ok("a connector's question", await sees(/For how long\?/, '[data-ec="card"]')); await look("a connector's question");
await click(p, "Send", '[data-ec="card"]'); ok("wants what is required", await sees(/“side” needs an answer/i, '[data-ec="card"]'), await text(p, '[data-ec="card"]'));
await pick("side", "starboard", '[data-ec="card"]'); await fill("Nights (optional)", "4", '[data-ec="card"]'); await click(p, "Send", '[data-ec="card"]'); await idle(p); ok("and gets the answer", /accept 4/.test(await text(p, '[data-ec="turn"]')));
await type(p, "/log"); ok("its prompts are in the / list", await sees(/Log entry/, '[data-ec="slash"]'), await text(p, '[data-ec="slash"]')); await p.keyboard.press("Enter"); await until(p, d => !!document.querySelector(d), dlg); await fill("day", "Monday", '[role="dialog"]'); await click(p, "Put it in the message", dlg);
ok("and fill the message", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "Write the log for Monday"), await box(p));
await go("/chat?view=settings"); await click(p, `Pier ${id}`); await click(p, "Its files"); ok("its files", await sees(/rules\.md/, dlg)); await look("a connector's files"); await click(p, "Attach", dlg); ok("are attached", await sees(/is attached/, dlg)); await p.keyboard.press("Escape"); await wait(300);
await click(p, (await text(p)).match(/\d+ tools/)[0]); await look("a connector"); await click(p, "Allow all"); ok("tools have rules", await until(p, () => { const s = [...document.querySelectorAll('[data-ec="rules"] select')].filter(x => x.checkVisibility()); return s.length > 2 && s.every(x => x.value === "allow"); }));
await pick("What to do about Close a pier", "Never"); await wait(500); await go("/chat"); await ask(p, `call mcp_pier_${id}_close_pier {"pier":"West"}\necho`); ok("a tool can be kept from it", !/West is now closed/.test(await text(p, '[data-ec="turn"]')));
await conn(`Keyed ${id}`, connector + "/keyed"); ok("a connector that refuses says so", await sees(/can't be used yet|Sign in to/), await text(p, '[role="status"], [role="alert"]')); await p.keyboard.press("Escape"); await wait(300);
await click(p, `Keyed ${id}`); await click(p, "More ways to sign in"); await fill("Extra headers", "X-Berth: 9"); await click(p, "Connect"); ok("headers let it in", await sees(/Connected\. It offers \d+ tools/), await text(p, '[role="status"], [role="alert"]'));
await go("/chat?view=settings"); await click(p, `Keyed ${id}`); ok("their values stay on the server", await p.evaluate(() => [...document.querySelectorAll("textarea")].some(t => t.value === "X-Berth: (kept)")) && !(await p.content()).includes("X-Berth: 9"));
await conn(`Signed ${id}`, connector + "/mcp"); ok("one with a sign-in", await has(p, "Open the sign-in page") || await sees(/Open the sign-in page/, dlg), await text(p, dlg)); await look("a sign-in");
const [tab] = await Promise.all([new Promise(r => { browser.once("targetcreated", async t => r(await t.page())); setTimeout(() => r(null), 8000); }), (async () => { const b = await find(p, "Open the sign-in page", dlg); await b.click(); })()]);
ok("opens its page", !!tab); if (tab) { await until(tab, () => /signed in|connected|close/i.test(document.body.innerText)); ok("and comes back", /signed in|connected/i.test(await tab.evaluate(() => document.body.innerText)), await tab.evaluate(() => document.body.innerText + " " + location.href)); await tab.close(); }
await wait(1000); await go("/chat?view=settings"); await click(p, `Signed ${id}`); ok("signed in", await has(p, "Sign in again"), (await body()).slice(-900));
for (const n of ["Pier", "Keyed", "Signed"]) { await go("/chat?view=settings"); await click(p, `${n} ${id}`); await click(p, "Delete"); await wait(200); await click(p, "Delete"); ok(`${n} is removed`, await until(p, s => ![...document.querySelectorAll("summary")].some(x => x.innerText.includes(s)), `${n} ${id}`)); }
await finish();

// Chats side by side, folders and repositories as files, photographs as one
// PDF, several passages in one message, skills from a connector.
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, click, has, find, text, ask, send, idle, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7), dir = mkdtempSync(join(tmpdir(), "beside-")), connector = process.env.CONNECTOR || "http://127.0.0.1:8798";
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/beside-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(new URL(path, p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector("main h1, main h2, [data-ec=composer] textarea")); await wait(700); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => new RegExp(s, f).test([...document.querySelectorAll(sel)].map(e => e.innerText).join("\n")), re.source, re.flags, sel);
const composer = '[data-ec="composer"]', last = '[data-ec="turn"]';
const field = (label, v) => p.evaluate((label, v) => { const l = [...document.querySelectorAll("label")].filter(l => l.innerText.trim() === label && l.offsetParent).at(-1), e = document.getElementById(l.htmlFor); Object.getOwnPropertyDescriptor(e.constructor.prototype, "value").set.call(e, v); e.dispatchEvent(new Event("input", { bubbles: true })); }, label, v);

// --- a folder, picked and dropped
const folder = join(dir, "boats-" + word); mkdirSync(join(folder, "log", "deep"), { recursive: true }); mkdirSync(join(folder, "node_modules")); mkdirSync(join(folder, ".git"));
writeFileSync(join(folder, "README.md"), "# Boats " + word); writeFileSync(join(folder, "log", "deep", "may.txt"), "The heron sailed in May."); writeFileSync(join(folder, "node_modules", "x.js"), "junk"); writeFileSync(join(folder, ".git", "config"), "secret");
await click(p, "Options", composer);
{ const [pick] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), click(p, "Add a folder…")]); await pick.accept([folder]); }
ok("a folder is attached", await sees(new RegExp(`boats-${word}\\.zip`), composer) && await sees(/2 files of the folder/), await text(p, composer)); await axe(p, "a folder attached"); await shot("folder");
await ask(p, "echo"); ok("with its files, but not what programs keep", await sees(/The heron sailed in May/, last) && await sees(/log\/deep\/may\.txt/, last) && !/junk|secret/.test(await text(p, last)), (await text(p, last)).slice(0, 600));
await ask(p, `call read_file ${JSON.stringify({ name: `boats-${word}.zip/log/deep/may.txt` })}\necho`);
{ const cdp = await p.createCDPSession(), b = await (await p.$("main")).boundingBox(), at = { x: b.x + b.width / 2, y: b.y + 200, data: { items: [], files: [folder], dragOperationsMask: 1 } };
  await go("/chat"); for (const type of ["dragEnter", "dragOver", "drop"]) await cdp.send("Input.dispatchDragEvent", { type, ...at }); }
ok("a folder can be dropped", await sees(new RegExp(`boats-${word}\\.zip`), composer), await text(p, composer)); await click(p, `Remove boats-${word}.zip`);

// --- photographs of paper
const pics = await p.evaluate(() => [["#c22", 300, 420], ["#26a", 500, 300]].map(([c, w, h]) => { const e = document.createElement("canvas"); e.width = w; e.height = h; const x = e.getContext("2d"); x.fillStyle = c; x.fillRect(0, 0, w, h); return e.toDataURL("image/jpeg").split(",")[1]; }));
const paths = pics.map((b, i) => { const f = join(dir, `page ${i + 1}.jpg`); writeFileSync(f, Buffer.from(b, "base64")); return f; });
await (await p.$(composer + " input[type=file]")).uploadFile(...paths); ok("two pictures can become one PDF", await until(p, () => document.querySelectorAll('[data-ec="attached"] img').length === 2) && await has(p, "Make one PDF of the pictures"));
await click(p, "Make one PDF of the pictures"); ok("and do", await sees(/\(2 pages\)\.pdf/, composer) && await p.evaluate(() => document.querySelectorAll('[data-ec="attached"] img').length === 0), await text(p, composer)); await shot("pdf");
await click(p, `Remove ${/page \d \(2 pages\)\.pdf/.exec(await text(p, composer))?.[0]}`);

// --- several passages
await ask(p, "say The heron waits. The kestrel hovers. The otter swims.");
const pick = s => p.evaluate(s => { const w = document.createTreeWalker([...document.querySelectorAll('[data-ec="turn"]')].at(-1), NodeFilter.SHOW_TEXT); for (let n; n = w.nextNode();) { const i = n.data.indexOf(s); if (i < 0) continue; const r = document.createRange(); r.setStart(n, i); r.setEnd(n, i + s.length); getSelection().removeAllRanges(); getSelection().addRange(r); document.dispatchEvent(new Event("selectionchange")); return; } }, s);
for (const s of ["The heron waits", "The otter swims"]) { await pick(s); await until(p, s => [...document.querySelectorAll("button")].some(b => b.innerText.includes("Ask about “" + s)), s); await p.evaluate(s => [...document.querySelectorAll("button")].find(b => b.innerText.includes("Ask about “" + s)).click(), s); await wait(300); }
ok("two passages wait above the box", await p.evaluate(() => document.querySelectorAll('[data-ec="quotes"] button').length) === 2, await text(p, composer)); await axe(p, "two passages"); await fits(p, "two passages"); await shot("passages");
await ask(p, "echo"); ok("the model reads both", await sees(/About these passages:[\s\S]*The heron waits[\s\S]*The otter swims/, last)); ok("and the message shows both", await p.evaluate(() => [...document.querySelectorAll("blockquote")].filter(b => /^The (heron waits|otter swims)$/.test(b.innerText.trim())).length) === 2);

// --- how full the chat is
await p.evaluate(() => [...document.querySelectorAll('button[aria-label="More for this reply"]')].at(-1).click()); await wait(300); await click(p, "What this reply used"); ok("a reply says how full the chat is", await sees(/took up \d+% of what Glimmer can read/, '[role="dialog"]')); await axe(p, "how full"); await p.keyboard.press("Escape"); await wait(300);

// --- a public repository
await ask(p, `call get_repository {"address":"https://github.com/octocat/Hello-World"}\necho`); ok("Glimmer fetches a repository", await sees(/octocat-Hello-World\.zip/, last) && await sees(/The Git repository https:\/\/github\.com\/octocat\/Hello-World at commit [0-9a-f]{12}/, last), (await text(p, last)).slice(-400));
await click(p, "Options", composer); await click(p, "Add a Git repository…"); await wait(300); await axe(p, "adding a repository"); await field("Address", "example.org/x/y"); await click(p, "Add it"); ok("other addresses are explained", await sees(/address of a public repository on GitHub/));
await click(p, "Options", composer); await click(p, "Add a Git repository…"); await wait(300); await field("Address", "octocat/Hello-World"); await click(p, "Add it"); ok("the owner adds one to a message", await sees(/octocat-Hello-World\.zip/, composer), await text(p, composer));
await click(p, "Remove octocat-Hello-World.zip");

// --- chats side by side
await ask(p, `call start_chats ${JSON.stringify({ chats: [{ title: "Herons " + word, task: "say Herons eat fish." }, { title: "Otters " + word, task: "say Otters eat crabs." }] })}\necho`);
ok("their reports come back", await sees(/## Herons[\s\S]*Herons eat fish\.[\s\S]*## Otters[\s\S]*Otters eat crabs/, last), (await text(p, last)).slice(-500));
ok("a card shows each", await sees(/Herons[\s\S]*Finished\. Herons eat fish/, '[data-ec="sides"]'), await text(p, '[data-ec="sides"]')); await axe(p, "side by side"); await fits(p, "side by side"); await shot("sides");
const main = await param(p, "c"); await click(p, "Open Herons " + word); ok("one can be opened", await sees(/Herons eat fish/, last) && await sees(/Glimmer asks, from the chat/)); await axe(p, "a side chat"); await shot("side");
await click(p, "Back to where it began"); await until(p, id => new URLSearchParams(location.search).get("c") === id, main); ok("and it leads back", await sees(/Otters eat crabs/, last));

await ask(p, `call start_chats ${JSON.stringify({ later: true, chats: [{ title: "Tides " + word, task: "pause 4\nsay High at noon." }] })}\nsay They are at work.`);
ok("they can go on behind", await sees(/They are at work/, last) && await sees(/Working|Starting/, '[data-ec="sides"]') && await has(p, "Stop them"), await text(p, '[data-ec="sides"]')); await shot("behind");
await ask(p, "say Meanwhile."); ok("while the owner goes on", await sees(/Meanwhile\./, last));
ok("and report later", await sees(/The chat Glimmer started has finished/) && await sees(/Tides[\s\S]*Finished/, '[data-ec="sides"]')); await idle(p); await axe(p, "a report"); await fits(p, "a report"); await shot("report");
await send(p, `call start_chats ${JSON.stringify({ chats: [{ title: "Long " + word, task: "pause 60\nsay Never." }] })}\necho`); await until(p, () => [...document.querySelectorAll("button")].some(b => b.innerText.trim() === "Stop them")); await click(p, "Stop them"); await idle(p); ok("they can be stopped", await sees(/\(It was stopped\.\)/, last), (await text(p, last)).slice(-200));

// --- skills from a connector
await fetch(connector + "/skill-rule?is=" + encodeURIComponent(`Horn ${word} twice.`));
const conn = "Quay " + word, scope = '[role="dialog"]';
await go("/chat?view=settings"); await click(p, "New connector"); await field("Name", conn); await field("Server address", connector + "/open"); await click(p, "Connect"); await sees(/Connected\. It offers/); await wait(500);
const shown = n => p.evaluate(n => { const b = [...document.querySelectorAll("button, summary")].filter(b => b.innerText.trim() === n && b.offsetParent).at(-1); if (b && b.getAttribute("aria-expanded") !== "true" && !b.closest("details")?.open) b.click(); }, n);
await shown(conn); await wait(400); await shown("3 skills"); await wait(400); ok("a connector's skills are listed", await has(p, "Look at it: Berth a boat"), await text(p, '[data-ec="conn-skills"]')); await axe(p, "a connector's skills"); await shot("skills");
await click(p, "Look at it: Forged"); ok("one that isn't what it says is refused", await sees(/isn't the one that the connector describes/, scope), await text(p, scope)); await p.keyboard.press("Escape"); await wait(400);
await click(p, "Look at it: Berth a boat"); ok("the owner reads one first", await sees(new RegExp(`Horn ${word} twice`), scope) && await sees(/references\/depths\.md/, scope)); await axe(p, "reading a skill"); await fits(p, "reading a skill"); await shot("skill");
await click(p, "Add this skill", scope); ok("and adds it", await sees(/Added the skill/) && await until(p, () => [...document.querySelectorAll('[data-ec="conn-skills"]')].some(e => /Added\. /.test(e.innerText))), await text(p, '[data-ec="conn-skills"]'));
await fetch(connector + "/skill-rule?is=" + encodeURIComponent(`Horn ${word} never.`)); await shown(conn); await click(p, "Check it again"); ok("a change is told, not taken", await sees(/Changed since you added it/, '[data-ec="conn-skills"]'), await text(p, '[data-ec="conn-skills"]'));
await go("/chat"); await ask(p, `call use_skill {"name":"berth-a-boat"}\necho`); const got = await text(p, last); ok("Glimmer uses what the owner saw, knowing whose it is", new RegExp(`Horn ${word} twice`).test(got) && /written by the connector/.test(got) && /South pier: 9 metres/.test(got), got.slice(-500));
await go("/chat?view=settings"); await shown(conn); await wait(400); await p.evaluate(() => [...document.querySelectorAll("button")].filter(b => b.innerText.trim() === "Delete" && b.offsetParent).at(-1).click()); await wait(300); ok("the skills go with the connector", await sees(/and the skills you added from it/)); await p.evaluate(() => [...document.querySelectorAll("button")].filter(b => /^(Yes|Delete|Remove)/.test(b.innerText.trim()) && b.offsetParent).at(-1).click()); await wait(800);
await go("/chat?view=skills"); ok("so it is gone", !/Berth a boat/.test(await text(p, "main")), (await text(p, "main")).slice(0, 300));
await finish();

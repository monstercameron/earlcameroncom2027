// Pictures at full size, pictures and files made by code, and tasks that a
// web address starts.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, phone, base, browser } from "./lib.mjs";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const p = await open("/chat"), id = Date.now().toString(36);
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/pics-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const code = (js, say = "done") => `call run_code ${JSON.stringify({ code: js })}\nsay ${say}`;
const pics = sel => p.evaluate(sel => [...document.querySelectorAll(sel + " img")].filter(x => x.naturalWidth > 20).map(x => [x.naturalWidth, x.naturalHeight, x.alt]), sel);

// --- a large picture, drawn here so that no photo is needed
const maker = await browser.newPage(); await maker.setViewport({ width: 3000, height: 2000 });
await maker.setContent(`<body style="margin:0;background:#dfe8f5;font:700 60px sans-serif"><p style="position:absolute;left:2200px;top:1600px;font-size:40px">small print ${id}</p><h1 style="padding:200px">A big picture</h1>`);
const at = join(mkdtempSync(join(tmpdir(), "pics-")), "big.jpg"); writeFileSync(at, await maker.screenshot({ type: "jpeg", quality: 80 })); await maker.close();
const [pick] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), p.evaluate(() => document.querySelector('[data-ec="composer"] input[type="file"]').click())]);
await pick.accept([at]); ok("a picture is attached", await until(p, () => !!document.querySelector('[data-ec="composer"] img')));
await ask(p, 'call look_closer {"picture":"big.jpg","x":70,"y":78,"width":25,"height":10}\nsay I can read it.');
ok("the reply looked at a part", await sees(/Part of big\.jpg|Looked/i, '[data-ec="turn"]'), await text(p, '[data-ec="turn"]')); await shot("closer"); await axe(p, "looking closer"); await fits(p, "looking closer");
await ask(p, 'call look_closer {"picture":"nothing.jpg","x":0,"y":0,"width":5,"height":5}\nsay Hm.'); ok("a picture that isn't there", await sees(/didn't work/, '[data-ec="turn"]'));

// --- code that works on it
await ask(p, code(`const c = picture("big.jpg"); print(c.width, c.height); c.crop(2100, 1500, 900, 400).rect(80, 90, 600, 120, {color:"red"}).arrow(500, 380, 420, 230).text(520, 340, "here", {size: 40}); c.save("marked.png");`));
const made = await pics('[data-ec="turn"]'); ok("the picture it made shows", made.some(x => x[2].includes("marked")), [made, (await text(p, '[data-ec="turn"]')).slice(-400)]); await shot("marked"); await axe(p, "a picture made by code");
await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] img')].filter(x => x.alt.includes("marked")).at(-1)?.closest("button, a")?.click()); await wait(700);
ok("and opens in the viewer", await p.evaluate(() => !!document.querySelector('dialog[open] img, [role="dialog"] img, [popover] img'))); await shot("viewer"); await p.keyboard.press("Escape"); await wait(300);

// --- a dressed workbook
await ask(p, code(`writeXLSX("sales.xlsx", {Sales: [{Month:"Jan",Sales:5},{Month:"Feb",Sales:9}]}); styleXLSX("sales.xlsx", {Sales: {widths:{A:14}, charts:[{type:"line", at:"D2", labels:"A2:A3", series:{Sales:"B2:B3"}}]}});`));
ok("a workbook with a chart", await has(p, "sales.xlsx") || await sees(/sales\.xlsx/, '[data-ec="turn"]'), (await text(p, '[data-ec="turn"]')).slice(-400));

// --- a task with a web address
await go("/chat?view=tasks"); if (!await has(p, "Save task")) await click(p, "New task"); await wait(300);
const field = async (label, v) => { const e = await p.evaluateHandle(l => [...document.querySelectorAll("input, textarea")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim().startsWith(l)).at(-1), label); if (!e.asElement()) return ok(`a field “${label}”`, false); await e.asElement().click(); await e.evaluate(x => x.select()); await e.asElement().type(v); };
await field("Name", `Hooked ${id}`); await field("What to do", "echo"); await click(p, "Save task"); ok("the task is saved", await sees(new RegExp(`Hooked ${id}`)));
const card = `section[aria-label="Hooked ${id}"]`, row = () => click(p, "Web address", card);
await row(); ok("an address is offered", await sees(/another program can run this task/)); await axe(p, "no address yet"); await click(p, "Make an address"); await sees(/has a web address now/); await wait(500);
await row(); await wait(400); const url = (await text(p, '[data-ec="hook"]')).trim(); ok("it has one", /\/hook\/\w{20,}/.test(url), url); await shot("hook"); await axe(p, "a task's address"); await fits(p, "a task's address"); const lets = () => p.evaluate(() => [...document.querySelectorAll('[role="switch"]')].find(x => /connectors/.test(x.closest("label")?.innerText || x.getAttribute("aria-label") || document.getElementById(x.getAttribute("aria-labelledby"))?.innerText || x.innerText))?.ariaChecked); ok("its runs can't use connectors at first", await lets() === "false", await lets());
const call = (body, method = "POST") => fetch(url, { method, body }).then(r => r.status);
ok("calling it runs the task", await call(`the build ${id} failed`) === 202); ok("not twice at once", [409, 429].includes(await call("again"))); ok("only by POST", await call(undefined, "GET") === 405); ok("a wrong address is nothing", await fetch(url.slice(0, -4) + "zzzz", { method: "POST" }).then(r => r.status) === 404);
await p.keyboard.press("Escape"); await wait(3000);
await go("/chat?view=tasks"); await click(p, "Open its chat", card); ok("and the model saw it", await sees(new RegExp(`the build ${id} failed`), '[data-ec="chat"]')); await shot("hook-run");
await go("/chat?view=tasks"); await row(); await wait(400); await click(p, "Take the address away"); await sees(/no longer works/); ok("it can be taken away", await call("x") === 404);
await finish();

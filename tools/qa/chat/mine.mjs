// The owner's own pictures and files in pages, more ways to change a page by
// hand, formulas that fill cells, cells made one, pasted texts by name, and
// earlier chats under @.
import { writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone, type } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7), dir = mkdtempSync(join(tmpdir(), "mine-"));
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/mine-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const draw = async (name, color) => { const f = join(dir, name); writeFileSync(f, Buffer.from(await p.evaluate(c => { const e = document.createElement("canvas"); e.width = 60; e.height = 40; const x = e.getContext("2d"); x.fillStyle = c; x.fillRect(0, 0, 30, 40); return e.toDataURL().split(",")[1]; }, color), "base64")); return f; };
const boat = await draw(`boat ${word}.png`, "#cc0000"), car = await draw(`car ${word}.png`, "#0000cc"), csv = join(dir, `trips-${word}.csv`);
writeFileSync(csv, "Day,Fish\n2026-01-05,5\n2026-01-06,9\n");
const attach = async (...f) => { await (await p.$('[data-ec="composer"] input[type=file]')).uploadFile(...f); await wait(900); };
const show = async t => { if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), t); await until(p, t => document.querySelector('[data-ec="doc"] h2')?.innerText === t, t); await wait(400); };
const outer = async () => { for (let i = 0; i < 80; i++) { const o = await p.$('[data-ec="doc"] iframe[data-canvas]'), f = o && await o.contentFrame(); if (f && await f.$("[data-tools-row], main iframe, td").catch(() => null)) return f; await wait(100); } };
const inner = async sel => { for (let i = 0; i < 80; i++) { const o = await outer(), e = await o.$("main iframe"), f = e && await e.contentFrame(); if (f && await f.$(sel).catch(() => null)) return f; await wait(100); } };
const source = id => p.evaluate(async id => (await fetch(`/canvas/${id}`, { headers: { Accept: "text/html" } }), (await fetch(`/canvas/${id}/download`)).text()), id);
const saved = async f => { await wait(150); return until(f, () => /^Saved$|^Not/.test(document.querySelector("[data-said]").textContent)); };
const clear = f => f.evaluate(() => { document.querySelector("[data-said]").textContent = ""; });

// --- pictures and files of the chat in a page
await attach(boat, csv);
const html = `<!doctype html><title>T</title><style>body{margin:16px;font:18px sans-serif;background:#ffeeaa}section{height:1600px}</style><h1>Trips</h1><img id="pic" src="chatfile:boat ${word}.png" alt="The boat"><p id="sum">…</p><section>Long</section><h2>End</h2><p>Last words</p><script>fetch("chatfile:trips-${word}.csv").then(r => r.text()).then(t => { document.getElementById("sum").textContent = "Fish: " + t.trim().split("\\n").slice(1).reduce((n, l) => n + +l.split(",")[1], 0); })</script>`;
await ask(p, `call write_document ${JSON.stringify({ name: "trips" + word, title: "Trips " + word, kind: "html", content: html })}\nsay There.`);
await show("Trips " + word);
const id = await param(p, "a"); let f = await inner("#pic");
ok("the owner's picture is in the page", await until(f, () => document.querySelector("#pic").naturalWidth === 60));
ok("with what was clear still clear", await f.evaluate(async () => { const c = document.createElement("canvas"); c.width = 60; c.height = 40; const x = c.getContext("2d"); x.drawImage(document.querySelector("#pic"), 0, 0); const d = x.getImageData(45, 20, 1, 1).data, r = x.getImageData(5, 20, 1, 1).data; return d[3] === 0 && r[0] === 204; }));
ok("and it can read a file", await until(f, () => document.querySelector("#sum").textContent === "Fish: 14"), await f.$eval("#sum", e => e.textContent));
await fits(p, "a page with a picture"); await shot("page");
const alone = await source(id); ok("a copy has the picture in it", /src="data:image\/png;base64,/.test(alone) && !/chat\/file/.test(alone));
await ask(p, `call write_document ${JSON.stringify({ name: "none" + word, title: "None", kind: "html", content: `<img src="chatfile:cat.png">` })}\necho`); ok("a file that isn't there is told", /there is no file called cat\.png/.test(await text(p, '[data-ec="turn"]')));
await ask(p, `call write_document ${JSON.stringify({ name: "comp" + word, title: "Component " + word, kind: "react", content: `export default () => <main><img src="chatfile:boat ${word}.png" alt="A boat" /></main>` })}\nsay There.`); await show("Component " + word);
f = await inner("img"); ok("in a component too", await until(f, () => document.querySelector("img").naturalWidth === 60));

// --- changing the page by hand
await p.goto(new URL(`/chat?c=${await param(p, "c")}&a=${id}`, p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="doc"] iframe[data-canvas]')); await wait(600);
await click(p, "Edit in place", '[data-ec="doc"]'); let o = await outer(); f = await inner("#pic[data-touch-at]"); await wait(600);
const tool = async k => { await o.$eval(`[data-do="${k}"]`, b => { b.scrollIntoView({ inline: "center", block: "nearest" }); b.click(); }); await wait(100); };
await (await f.$("h1")).click(); await p.keyboard.press("Escape"); await wait(200); ok("a heading isn't a picture", await o.$eval('[data-do="picture"]', b => b.disabled) && !await o.$eval('[data-do="space"]', b => b.disabled));
await tool("space"); await until(o, () => !!document.querySelector("dialog[open]")); await axe(p, "size and space"); await o.evaluate(() => { const d = document.querySelector("dialog"); d.querySelector("[name=width]").value = "50%"; d.querySelector("[name=padding]").value = "12"; d.querySelector("[name=round]").value = "8px"; [...d.querySelectorAll("button")].find(b => b.textContent === "Change").click(); }); await saved(o);
const kept = async () => p.evaluate(async id => (await (await fetch(`/canvas/${id}/touch`, { method: "POST", body: JSON.stringify({ Do: "all", All: [] }) })).json()).text, id);
ok("width, space and corners", /<h1 style="padding: 12px; width: 50%; max-width: 100%; border-radius: 8px">/.test(await kept()), (await kept()).slice(0, 400));
await (await f.$("#pic")).click(); await wait(200);
const [chooser] = await Promise.all([p.waitForFileChooser(), tool("picture")]); await clear(o); await chooser.accept([car]); await saved(o); f = await inner("#pic[data-touch-at]");
ok("another picture", await until(f, () => { const c = document.createElement("canvas"), i = document.querySelector("#pic"); if (!i.naturalWidth) return false; c.width = 60; c.height = 40; const x = c.getContext("2d"); x.drawImage(i, 0, 0); return x.getImageData(5, 20, 1, 1).data[2] === 204; })); await wait(500);
await f.evaluate(() => scrollTo(0, document.documentElement.scrollHeight)); await wait(400); const y = await f.evaluate(() => scrollY); await (await f.$("h2")).click(); await p.keyboard.press("Escape"); await wait(200);
await clear(o); await o.evaluate(() => { const b = document.querySelector('[data-do="remove"]'); b.click(); b.click(); }); await saved(o); await wait(300); const left = await kept();
ok("Delete pressed twice takes one thing", !left.includes("<h2>") && left.includes("Last words"), left.slice(-400));
f = await inner("#pic[data-touch-at]"); await wait(600); ok("the page stays where it was", await until(f, y => Math.abs(scrollY - y) < 120, y), [y, await f.evaluate(() => scrollY)]); await shot("touch");

// --- a sheet whose formulas fill cells
const day = "2026-01-05";
await p.goto(new URL("/chat", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(500);
await ask(p, `call write_document ${JSON.stringify({ name: "catch" + word, title: "Catch " + word, kind: "sheet", content: `=== Catch ===\n@@ merge F1:G1\n@@ list B2:B4 =Piers!A1:A2\nDay,Pier,Fish,,Next,"North, best first",\n${day},North,5,,=A2+30,"=SORT(FILTER(A2:C4,B2:B4=""North""),3,-1)"\n2026-01-06,South,7\n2026-01-07,North,9\n,,"=SUMPRODUCT((B2:B4=""North"")*C2:C4)"\n=== Piers ===\nNorth\nSouth\n` })}\necho`);
ok("no formula is said to fail", !/don't work/.test(await text(p, '[data-ec="turn"]')), (await text(p, '[data-ec="turn"]')).slice(-300)); await show("Catch " + word);
const sheet = await param(p, "a"); await p.goto(new URL("/canvas/" + sheet, p.url()).href, { waitUntil: "load" });
const td = (r, c) => p.evaluate((r, c) => { const t = document.querySelector(`[data-pane]:not([hidden]) td[data-r="${r}"][data-c="${c}"]`); return { v: t?.textContent, f: t?.dataset.f, span: t?.colSpan, hidden: t?.hidden, wide: t?.getBoundingClientRect().width }; }, r, c);
ok("a formula fills more cells", (await td(1, 5)).v === "2026-01-07" && (await td(1, 7)).v === "9" && (await td(2, 7)).v === "5" && (await td(2, 7)).f === "", [await td(1, 5), await td(2, 7)]);
ok("dates count", (await td(1, 4)).v === "2026-02-04", await td(1, 4)); ok("sums over conditions", (await td(4, 2)).v === "14", await td(4, 2));
ok("two cells are one", (await td(0, 5)).span === 2 && (await td(0, 6)).hidden && (await td(0, 5)).wide > (await td(1, 5)).wide * 1.5, [await td(0, 5), await td(0, 6)]);
await axe(p, "a sheet with cells made one"); await fits(p, "a sheet with cells made one"); await shot("sheet");
const spot = (r, c) => p.evaluate((r, c) => { const t = document.querySelector(`td[data-r="${r}"][data-c="${c}"]`); t.scrollIntoView({ block: "center", inline: "center" }); const b = t.getBoundingClientRect(); return [b.x + b.width / 2, b.y + b.height / 2]; }, r, c);
await p.mouse.click(...await spot(2, 0)); await p.keyboard.down("Alt"); await p.keyboard.up("Alt");
ok("choices from other cells", await p.evaluate(() => JSON.parse(document.querySelector("[data-sheet]").dataset.lists)[0].join()) === "North,South");
const sum = async fn => { await clear(p); await fn(); return saved(p); };
await p.mouse.click(...await spot(0, 0)); await p.keyboard.down("Shift"); await p.mouse.click(...await spot(0, 1)); await p.keyboard.up("Shift"); await sum(() => p.select('select[data-do="cells"]', "merge")); ok("cells are made one by hand", (await td(0, 0)).span === 2 && (await td(0, 1)).hidden, [await td(0, 0), await p.$eval("[data-said]", e => e.textContent), await source(sheet)]);
await p.mouse.click(...await spot(0, 0)); await sum(() => p.select('select[data-do="cells"]', "merge-")); ok("and parted", (await td(0, 0)).span === 1 && !(await td(0, 1)).hidden);

// --- pasted texts, and earlier chats
await p.goto(new URL("/chat", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(700);
const paste = t => p.evaluate(t => { const d = new DataTransfer(); d.setData("text/plain", t); document.querySelector('[data-ec="composer"] textarea').dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); }, t);
await paste("Dear council, " + "the wall is falling. ".repeat(600)); await wait(500); await paste("Minutes of May\n" + "it was said. ".repeat(900));
ok("pasted texts are called by their words", await until(p, () => { const t = document.querySelector('[data-ec="composer"]').innerText; return /Pasted text \(Dear council/.test(t) && /Pasted text \(Minutes of May/.test(t); }), await text(p, '[data-ec="composer"]'));
await p.evaluate(() => [...document.querySelectorAll('[data-ec="composer"] button[aria-label^="Remove"]')].forEach(b => b.click())); await wait(300);
const title = await p.evaluate(() => document.querySelector('[data-ec="chats"] a[href*="c="]')?.innerText.trim() || "");
await type(p, "@" + (title.slice(0, 12) || "Trips")); await wait(400); const row = await p.evaluate(() => [...document.querySelectorAll('#chat-slash [role="option"]')].find(r => /An earlier chat/.test(r.innerText))?.innerText);
ok("an earlier chat is offered under @", !!row, [title, await text(p, "#chat-slash")]); await axe(p, "the @ list"); await shot("at");
await p.evaluate(() => [...document.querySelectorAll('#chat-slash [role="option"]')].find(r => /An earlier chat/.test(r.innerText))?.click()); ok("and is attached", await until(p, () => /Chat - /.test(document.querySelector('[data-ec="composer"]').innerText)), await text(p, '[data-ec="composer"]'));
await finish();

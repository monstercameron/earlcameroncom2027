// The notebook in replies: cards that can be worked on where they are, and
// apps that use glimmer.notebook.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, phone, base, param, browser } from "./lib.mjs";

const p = await open("/chat"), w = Math.random().toString(36).slice(2, 7);
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/onbook-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const card = (re, all = false) => until(p, (s, f) => new RegExp(s, f).test([...document.querySelectorAll('[data-book]')].at(-1)?.innerText || ""), re.source, re.flags);
const gone = re => until(p, (s, f) => !new RegExp(s, f).test([...document.querySelectorAll('[data-book]')].at(-1).innerText), re.source, re.flags);
const input = async label => { let e; for (let i = 0; i < 40; i++) { e = (await p.evaluateHandle(l => [...document.querySelectorAll("[data-book] input,[data-book] textarea,[data-book] select")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim() === l).at(-1), label)).asElement(); if (e) return e; await wait(100); } ok(`there is a field “${label}”`, false); };
const field = async (label, v) => { const e = await input(label); if (!e) return; await e.evaluate(x => x.scrollIntoView({ block: "center" })); await e.focus(); await e.evaluate(x => x.select?.()); await p.keyboard.press("Backspace"); await e.type(v); };
const tick = async name => { const e = (await p.evaluateHandle(n => [...document.querySelectorAll('[data-book] input[type=checkbox], [data-book] [role=checkbox]')].findLast(x => (x.ariaLabel || x.labels?.[0]?.innerText || "") === "Done: " + n), name)).asElement(); if (!ok(`there is a box for “${name}”`, !!e)) return; await e.evaluate(x => x.click()); await wait(400); };
const option = async (name, what) => { await click(p, `Options for ${name}`, "[data-book]"); await wait(200); await click(p, what); };
const book = async (kind, q) => { const n = await open(`/chat?view=notebook&k=${kind}`); await wait(900); const t = await text(n, '[data-ec="notebook"]'); await n.close(); return t; };

// --- a list
await ask(p, `call save_todos {"todos":[{"title":"Milk ${w}","list":"Shop ${w}"},{"title":"Eggs ${w}","list":"Shop ${w}"}]}\ncall show_notebook {"kind":"todo","list":"Shop ${w}"}\nsay Here it is.`);
ok("a list is in the reply", await card(new RegExp(`Shop ${w}[^]*Milk ${w}[^]*Eggs ${w}`))); await axe(p, "a list in a reply"); await fits(p, "a list in a reply"); await shot("list");
await field("Add to it", `Flour ${w}`); await p.keyboard.press("Enter"); ok("it can be added to", await card(new RegExp(`Flour ${w}`))); ok("the field is ready for more", await (await input("Add to it")).evaluate(x => x.value === ""));
await tick(`Milk ${w}`); ok("ticked, it stays, as done", await card(new RegExp(`Flour[^]*Milk ${w}[^]*Done on`)));
await option(`Eggs ${w}`, "Edit"); await field("What to do", `Six eggs ${w}`); await axe(p, "a form in a reply"); await fits(p, "a form in a reply"); await shot("form"); await click(p, "Save", "[data-book]"); ok("it can be changed in place", await card(new RegExp(`Six eggs ${w}`)) && !await param(p, "view"));
await option(`Flour ${w}`, "Delete"); ok("and deleted", await gone(new RegExp(`Flour ${w}`))); ok("which says how to undo it", await until(p, () => /you can put it back/.test(document.body.innerText)));
ok("the notebook has all that", await (async () => { const t = await book("todo"); return t.includes(`Six eggs ${w}`) && !t.includes(`Flour ${w}`); })());
await p.reload({ waitUntil: "domcontentloaded" }); ok("the card shows it as it is now", await card(new RegExp(`Six eggs ${w}`)) && await gone(new RegExp(`Flour ${w}`)));
const q = await open("/chat?view=notebook"); await until(q, w => document.body.innerText.includes("Six eggs " + w), w); await q.evaluate(w => [...document.querySelectorAll('[data-ec="notebook"] input[type=checkbox],[data-ec="notebook"] [role=checkbox]')].find(x => (x.ariaLabel || "") === "Done: Six eggs " + w).click(), w); await p.bringToFront(); ok("a change elsewhere shows in the card", await until(p, w => (document.querySelectorAll("[data-book]")[document.querySelectorAll("[data-book]").length - 1].innerText.match(/Done on/g) || []).length === 2, w)); await q.close();

// --- one entry, and other kinds
await ask(p, `call save_people {"people":[{"name":"Ana ${w}","phones":[{"label":"mobile","value":"+351 912 000 111"}]}]}\nsay Kept.`);
ok("a person can be called from the card", await until(p, () => !!document.querySelector('[data-book="one"] a[href="tel:+351912000111"]'))); await axe(p, "a person in a reply"); await fits(p, "a person in a reply"); await shot("person");
await click(p, "Edit", "[data-book]"); await field("Name", `Anna ${w}`); await click(p, "Save", "[data-book]"); ok("and changed there", await card(new RegExp(`Anna ${w}`)) && !await param(p, "view"));
await click(p, "Delete", "[data-book]"); ok("and deleted there, without leaving", await card(/deleted|put it back/i) && !await param(p, "view"), await text(p, "[data-book]"));
await ask(p, `call save_note {"title":"Knots ${w}","text":"## Bowline\\n\\nthe rabbit"}\ncall show_notebook {"kind":"note","query":"${w}"}\nsay Notes.`);
ok("notes are listed", await card(new RegExp(`Knots ${w}`))); await ask(p, `call show_notebook {"kind":"plan","title":"Next days"}\nsay Plans.`); await click(p, "New plan", "[data-book]"); await field("What", `Sail ${w}`); await click(p, "Save", "[data-book]"); ok("a plan can be made in a reply", await card(new RegExp(`Sail ${w}`)), await text(p, "[data-book]")); await fits(p, "plans in a reply"); await shot("plans");

// --- an app of Glimmer's own
const html = `<ul id="l"></ul><form id="f"><label>New <input name="t"></label><button>Add</button></form><p id="e" role="alert"></p><script>
const $ = s => document.querySelector(s), nb = glimmer.notebook, say = e => { $("#e").textContent = e.message; };
const draw = async () => { try { const l = await nb.list({ kind: "todo", list: "App ${w}", done: true }); $("#l").replaceChildren(...l.map(e => { const li = document.createElement("li"), t = document.createElement("span"), c = document.createElement("button"), x = document.createElement("button"), r = document.createElement("button"); t.textContent = e.title + (e.done ? " done" : ""); c.textContent = "Tick"; x.textContent = "Remove"; r.textContent = "Rename"; c.onclick = () => nb.tick(e, !e.done).then(draw, say); x.onclick = () => nb.remove(e.id).then(draw, say); r.onclick = () => nb.save({ id: e.id, title: e.title + "!" }).then(draw, say); li.append(t, c, r, x); return li; })); $("#e").textContent = "ready " + l.length; } catch (e) { say(e); } };
$("#f").onsubmit = e => { e.preventDefault(); nb.save({ kind: "todo", title: e.target.t.value, list: "App ${w}" }).then(() => { e.target.reset(); return draw(); }, say); };
nb.onChange(draw); draw();<` + `/script>`;
const outer = async (pg = p) => (await pg.evaluateHandle(() => [...document.querySelectorAll('[data-ec="inline"] iframe')].at(-1))).asElement()?.contentFrame();
const inner = async pg => { for (let i = 0; i < 100; i++) { const f = await outer(pg), c = f?.childFrames()[0]; if (c && await c.evaluate(() => !!document.querySelector("#e")).catch(() => false)) return [f, c]; await wait(100); } return []; };
const inside = async (f, fn, ...a) => { for (let i = 0; i < 80; i++) { if (await f.evaluate(fn, ...a).catch(() => false)) return true; await wait(100); } console.log("     inside:", await f.evaluate(() => document.body.innerText).catch(e => e.message)); return false; };
const answer = async (f, label) => { for (let i = 0; i < 60; i++) { if (await f.evaluate(l => { const b = [...document.querySelectorAll("dialog button")].find(b => b.textContent === l); if (b) b.click(); return !!b; }, label).catch(() => false)) return true; await wait(100); } return false; };
const app = name => `call show_app ${JSON.stringify({ name, title: name, html })}\nsay There.`;
await ask(p, app(`app-${w}`)); let [f, a] = await inner(); if (!ok("an app is in the reply", !!a)) await finish();
ok("it asks before it can see the notebook", await until(f, () => /read and change your notebook/.test(document.querySelector("dialog")?.innerText || ""))); await shot("asks");
ok("nothing is read before that", await a.evaluate(() => document.querySelector("#e").textContent === "")); await answer(f, "Don't allow"); ok("a no is a no", await inside(a, () => /said no/.test(document.querySelector("#e").textContent)));
await p.reload({ waitUntil: "domcontentloaded" }); [f, a] = await inner(); ok("it is asked again later", await answer(f, "Always allow")); ok("a yes lets it in", await inside(a, () => /^ready 0/.test(document.querySelector("#e").textContent)));
const put = async t => { await a.evaluate(t => { document.querySelector("[name=t]").value = t; document.querySelector("#f").requestSubmit(); }, t); };
const on = l => a.evaluate(l => [...document.querySelectorAll("#l button")].find(b => b.textContent === l).click(), l);
await put("Rope"); ok("it adds to it", await inside(a, () => /Rope/.test(document.querySelector("#l").textContent))); await on("Rename"); ok("changes it", await inside(a, () => /Rope!/.test(document.querySelector("#l").textContent))); await on("Tick"); ok("ticks it", await inside(a, () => /Rope! done/.test(document.querySelector("#l").textContent))); await on("Tick"); await inside(a, () => !/done/.test(document.querySelector("#l").textContent)); await shot("app"); await fits(p, "an app with the notebook");
ok("the notebook has it", (await book("todo")).includes("Rope!"));
const q2 = await open("/chat?view=notebook"); await until(q2, () => document.body.innerText.includes("Rope!")); await q2.evaluate(() => [...document.querySelectorAll('[data-ec="notebook"] input[type=checkbox],[data-ec="notebook"] [role=checkbox]')].find(x => (x.ariaLabel || "") === "Done: Rope!").click()); await wait(500); await p.bringToFront(); ok("it hears of a change elsewhere", await inside(a, () => /Rope! done/.test(document.querySelector("#l").textContent))); await q2.close();
await on("Remove"); ok("and deletes", await inside(a, () => /^ready 0/.test(document.querySelector("#e").textContent)));
await p.reload({ waitUntil: "domcontentloaded" }); [f, a] = await inner(); ok("it doesn't ask again after “always”", await inside(a, () => /^ready/.test(document.querySelector("#e").textContent)) && !await f.evaluate(() => !!document.querySelector("dialog")));

// --- nobody else can
const at = await f.evaluate(() => location.pathname.replace(/\/embed$/, "")); const mine = await p.evaluate(async at => (await fetch(at + "/notebook", { method: "POST", body: '{"do":"list","args":{}}' })).status, at);
const anon = await fetch(base + at + "/notebook", { method: "POST", body: '{"do":"list","args":{},"ok":"always"}' }), said = await anon.text();
ok("the owner's page can, a stranger can't", mine === 200 && anon.status >= 400 && !/"out"|"title"/.test(said), [mine, anon.status, said]);
await finish();

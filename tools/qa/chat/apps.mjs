// Small apps in a reply (show_app): fields that work things out, forms that
// answer, things that are kept, and what the reader can do with them.
import { ok, open, click, size, has, text, ask, idle, turns, axe, fits, finish, until, wait, phone, base, param } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/apps-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const app = (name, title, html) => `call show_app ${JSON.stringify({ name, title, html })}`;
const last = async () => { // the page of the last app in the chat
  for (let i = 0; i < 120; i++) {
    const outer = await p.evaluateHandle(() => [...document.querySelectorAll('[data-ec="inline"] iframe')].at(-1));
    const f = outer.asElement() && await outer.asElement().contentFrame(), inner = f && f.childFrames()[0];
    if (inner && await inner.evaluate(() => document.readyState === "complete" && !!window.app).catch(() => false)) return inner;
    await wait(100);
  }
  return null;
};
const inside = async (f, fn, ...a) => { for (let i = 0; i < 60; i++) { const v = await f.evaluate(fn, ...a).catch(() => null); if (v) return v; await wait(100); } return null; };
const set = (f, name, v) => f.evaluate((n, v) => { const e = document.querySelector(`[name="${n}"]`); e.value = v; e.dispatchEvent(new Event("input", { bubbles: true })); }, name, v);
const out = (f, sel) => f.evaluate(s => document.querySelector(s)?.textContent, sel);
const press = async (f, sel) => { const e = await f.$(sel); await e.evaluate(x => x.scrollIntoView({ block: "center" })); await wait(150); await e.click(); }; // a real press, which sending needs
const look = async (f, name) => {
  const bad = await f.evaluate(async src => { if (!window.axe) (0, eval)(src); const r = await axe.run(document, { rules: { region: { enabled: false }, "page-has-heading-one": { enabled: false }, "landmark-one-main": { enabled: false } } }); return r.violations.map(v => v.id + " " + v.nodes[0].target + " " + (v.nodes[0].any[0]?.message || "")); }, await axeSource());
  ok("accessible inside: " + name, !bad.length, bad);
  const over = await f.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight]); ok("it fits its frame: " + name, over[0] <= 1 && over[1] <= 4, over);
};
let src; const axeSource = async () => src ??= (await import("node:fs")).readFileSync(new URL("../node_modules/axe-core/axe.min.js", import.meta.url), "utf8");

// --- a calculator without a script
await ask(p, app("loan", "Mortgage calculator", `<div class="grid">
<label>Loan <input name="loan" type="number" min="0" step="1000" value="300000"></label>
<label>Years <input name="years" type="range" min="5" max="40" value="30"></label>
<label>Interest, % a year <input name="rate" type="number" min="0" step="0.05" value="4.5"></label>
<label>Currency <select name="cur"><option>USD</option><option selected>EUR</option></select></label></div>
<label><input type="checkbox" name="extra"> Pay extra each month</label>
<label data-show="extra">Extra <input name="more" type="number" value="100"></label>
<div class="card grid"><p class="stat">Each month <output name="monthly" data-value="pmt(rate / 1200, years * 12, loan) + (extra ? more : 0)" data-format="money:cur"></output></p>
<p class="stat">Interest in all <output id="interest" data-value="monthly * years * 12 - loan" data-format="money:cur"></output></p>
<label>Share of income <meter data-value="monthly" data-max="5000" min="0"></meter></label></div>`) + "\nsay It assumes a fixed rate.");
let f = await last(); ok("an app is in the reply", !!f); if (!f) await finish();
ok("the reply goes on after it", (await turns(p)).at(-1).includes("It assumes a fixed rate") || /It assumes a fixed rate/.test(await text(p, '[data-ec="turn"]')));
ok("nothing opened beside the chat", !await param(p, "a"));
const money = async (sel, want) => { const got = await inside(f, (s, w) => { const t = document.querySelector(s).textContent; return t.replace(/\s/g, "").includes(w) && t; }, sel, want); return ok(`${sel} is ${want}`, !!got, await out(f, sel)); };
await money('[name="monthly"]', "€1,520.06"); await money("#interest", "247,220"); await look(f, "a calculator"); await axe(p, "an app in a reply"); await fits(p, "an app in a reply"); await shot("calculator");
await set(f, "rate", "0"); await money('[name="monthly"]', "€833.33");
await set(f, "rate", ""); ok("an empty field isn't a mistake", await out(f, '[name="monthly"]') === "–", await out(f, '[name="monthly"]')); await set(f, "rate", "3");
await f.select('[name="cur"]', "USD"); await money('[name="monthly"]', "$1,264.81");
ok("a hidden field stays hidden", await f.evaluate(() => !document.querySelector("[name=more]").checkVisibility()));
await press(f, "[name=extra]"); await money('[name="monthly"]', "$1,364.81"); ok("and shows when it matters", await f.evaluate(() => document.querySelector("[name=more]").checkVisibility()));
await set(f, "years", "10"); ok("a slider says where it is", await out(f, ".slide output") === "10");
await wait(900); await p.reload({ waitUntil: "domcontentloaded" }); f = await last();
ok("what was entered is kept", await inside(f, () => document.querySelector("[name=years]").value === "10" && document.querySelector("[name=extra]").checked && document.querySelector("[name=cur]").value === "USD"), await f.evaluate(() => localStorage.getItem("fields")));

// --- changing it, and reading what is in it
await ask(p, `call edit_document {"name":"loan"}\necho`); ok("the model can read what was entered", await until(p, () => /What the owner has entered/.test([...document.querySelectorAll('[data-ec="turn"]')].at(-1).textContent)) && /years/.test(await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"]')].at(-1).textContent)));
await ask(p, `call edit_document {"name":"loan","old_text":"Each month","new_text":"Every month"}\nsay Changed.`); f = await last();
ok("a changed app is in the new reply", /Every month/.test(await inside(f, () => document.body.innerText)) && await inside(f, () => document.querySelector("[name=years]").value === "10"));

// --- a form that answers
await ask(p, app("trip", "Trip details", `<form data-send="My trip"><div class="grid"><label>Where to <input name="where" required placeholder="A city"></label><label>From <input type="date" name="from" value="2027-05-02"></label></div>
<fieldset><legend>What you like</legend><label><input type="checkbox" name="likes" value="food" checked> Food</label><label><input type="checkbox" name="likes" value="art" checked> Art</label><label><input type="checkbox" name="likes" value="sea"> The sea</label></fieldset>
<fieldset><legend>Pace</legend><div class="row"><label><input type="radio" name="pace" value="slow"> Slow</label><label><input type="radio" name="pace" value="fast"> Fast</label></div></fieldset>
<label>Anything else <textarea name="notes"></textarea></label><p class="stat">Days left <output data-value="days('2027-05-01', from)"></output></p>
<div class="row"><button>Send</button><button type="reset" class="quiet">Clear</button></div></form>`) + "\nsay Tell me.");
f = await last(); await look(f, "a form"); await shot("form"); const before = (await turns(p)).length;
await press(f, "form button"); await wait(400); ok("a required field is asked for", (await turns(p)).length === before && await f.evaluate(() => document.activeElement.name === "where"));
await f.type("[name=where]", "Rome"); await press(f, "[name=pace][value=slow]"); await f.type("[name=notes]", "No early trains\nNo museums"); await shot("form-filled");
await press(f, "form button"); await until(p, n => document.querySelectorAll('[data-ec="turn"]').length > n, before); await idle(p);
const said = await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"]')].map(x => x.innerText).filter(x => /My trip/.test(x)).at(-1) || "");
ok("its answers are a message", /Where to: Rome/.test(said) && /What you like: Food, Art/.test(said) && /Pace: Slow/.test(said) && /No early trains/.test(said) && /Days left: 1/.test(said) && !/The sea/.test(said), said);
ok("and it says so", await inside(f, () => /Sent to the chat/.test(document.body.innerText)));

// --- an app with a script that keeps a list
await ask(p, app("habits", "Packing list", `<form class="row" id="add"><label>New thing <input name="thing" autocomplete="off"></label><button>Add</button></form><ul class="plain" id="list"></ul><p id="left" role="status"></p><button type="button" id="alone">Tell the chat by itself</button>
<script>const s = app.keep({ items: [{ t: "Passport", d: false }] }, s => {
 list.replaceChildren(...s.items.map(i => { const li = document.createElement("li"), l = document.createElement("label"), c = document.createElement("input"); c.type = "checkbox"; c.checked = i.d; c.onchange = () => { i.d = c.checked; app.save(); }; l.append(c, i.t); if (i.d) l.className = "done"; li.append(l); return li; }));
 left.textContent = s.items.filter(i => !i.d).length + " left"; });
add.onsubmit = e => { e.preventDefault(); if (add.thing.value) s.items.push({ t: add.thing.value, d: false }); add.reset(); app.save(); };
glimmer.submit("Sent without being asked").catch(e => document.title = "refused: " + e.message);</script>`) + "\nsay Pack.");
f = await last(); await f.type("[name=thing]", "Boots"); await p.keyboard.press("Enter"); await press(f, "#list input"); ok("a list grows and is ticked off", await inside(f, () => document.querySelectorAll("#list li").length === 2 && left.textContent === "1 left")); await look(f, "a list"); await shot("list");
await wait(900); await p.reload({ waitUntil: "domcontentloaded" }); f = await last(); if (!f) { await shot("lost"); console.log((await text(p)).slice(-700)); } ok("the list is kept", await inside(f, () => document.querySelectorAll("#list li").length === 2 && left.textContent === "1 left"));
await wait(800); ok("a page can't write to the chat by itself", !(await text(p, '[data-ec="turn"]')).includes("Sent without being asked\n") && await inside(f, () => /refused/.test(document.title)), await f.evaluate(() => document.title));

// --- the ways to it
await click(p, "Open beside the chat"); ok("it opens beside the chat", !!await until(p, () => new URLSearchParams(location.search).get("a"))); await wait(1200); await fits(p, "an app beside the chat"); await shot("beside");
const id = await param(p, "a"), alone = await p.browser().newPage(); await alone.setViewport({ width: phone ? 390 : 1440, height: 900 }); await alone.setCookie(...await p.cookies(base)); await alone.goto(base + "/canvas/" + id); await wait(1500);
const solo = alone.frames().find(x => x.parentFrame()); ok("it has a page of its own", solo && await inside(solo, () => /left/.test(document.body.innerText))); if (process.env.SHOTS) await alone.screenshot({ path: `${process.env.SHOTS}/apps-alone-${phone ? "phone" : "wide"}.png` }); await alone.close();
const file = await p.evaluate(async id => (await fetch(`/canvas/${id}/download?as=html`)).text(), id); ok("it can be saved as a file that works alone", /data-value/.test(file) && !/src="glimmer-app/.test(file), file.slice(0, 200));

// --- one with a mistake
await p.goto(base + "/chat"); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(500);
await ask(p, app("broken", "Broken", `<label>A <input name="a" value="1"></label><output data-value="a * nothing"></output>`) + "\necho"); await last();
ok("a mistake is told, with a way to fix it", await until(p, () => /nothing is not defined/.test(document.body.innerText)), (await text(p, '[data-ec="turn"]')).slice(-500)); await shot("mistake");
const had = await size(p); await click(p, "Ask Glimmer to fix it"); await until(p, n => Math.max(0, ...[...document.querySelectorAll("article[aria-setsize]")].map(x => +x.ariaSetSize)) >= n + 2 && !document.querySelector('[data-ec="live"]'), had);
ok("asking for the fix goes on with the chat", await size(p) === had + 2 && await until(p, () => /has a mistake\. Find the cause/.test(document.body.innerText)), [had, await size(p)]);
await ask(p, app("broken2", "Broken", `<label>A <input name="a" value="1"></label><output data-value="a * "></output>`) + "\necho"); ok("the model hears of one it can't run", /isn't an expression/.test(await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"]')].at(-1).textContent)));
await finish();

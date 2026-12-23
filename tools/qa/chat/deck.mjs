// Slides in a canvas: themes, layouts, changing them in place, the order,
// presenting, and the speaker's window.
import { ok, open, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat");
const shot = async (n, on = p) => { if (process.env.SHOTS) await on.screenshot({ path: `${process.env.SHOTS}/deck-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7);
const src = "@@ theme ocean\n\n@@ layout title\n# Tides\n\nA short talk\n\nNotes: Smile first.\n\n---\n\n## Two sides\n\n- *in* one\n- two\n\n@@ next\n\n| a | b |\n|---|---|\n| x | z |\n\n---\n\n@@ layout section\n# Next\n\n---\n\n@@ layout big\n# 98%\n\nof it is salt\n\n---\n\n@@ layout quote\n> The sea, the sea\n\nXenophon";
await ask(p, `call write_document ${JSON.stringify({ name: "tides" + word, title: "Tides " + word, kind: "slides", content: src })}\nsay done`);
if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), "Tides " + word);
await until(p, () => !!new URLSearchParams(location.search).get("a"));
const id = await param(p, "a");
await p.goto(new URL("/canvas/" + id, p.url()).href, { waitUntil: "load" });

const said = re => until(p, re => new RegExp(re).test(document.querySelector("[data-said]").textContent), re);
const saved = async fn => { await p.evaluate(() => { document.querySelector("[data-said]").textContent = ""; }); await fn(); return said("^Saved$|^Not saved"); };
const md = () => p.evaluate(async id => (await fetch(`/canvas/${id}/download`)).text(), id);
const css = (sel, k) => p.evaluate((sel, k) => getComputedStyle(document.querySelector(sel))[k], sel, k);
const under = (n, what) => p.evaluateHandle((n, what) => document.querySelectorAll("[data-under]")[n - 1].querySelector(`[data-do="${what}"]`), n, what);
const slide = n => p.evaluate(n => document.querySelectorAll("[data-slide]")[n - 1]?.innerText, n);
const piece = async t => { const h = await p.evaluateHandle(t => [...document.querySelectorAll("[data-at]")].find(x => x.dataset.src === t), t); await h.evaluate(x => x.scrollIntoView({ block: "center" })); await h.click(); return h; };

// --- looks
ok("the theme's colours", await css("[data-slide]", "backgroundColor") === "rgb(14, 58, 83)", await css("[data-slide]", "backgroundColor"));
ok("five slides, a section in the accent colour", await p.evaluate(() => document.querySelectorAll("[data-slide]").length) === 5 && await css("[data-layout=section]", "backgroundColor") === "rgb(255, 200, 87)");
ok("two columns side by side", await p.evaluate(() => { const [a, b] = document.querySelectorAll("[data-cols]>div"); const x = a.getBoundingClientRect(), y = b.getBoundingClientRect(); return y.left >= x.right && Math.abs(x.top - y.top) < 2; }));
ok("no marks are shown", !/@@/.test(await text(p, "[data-deck]")));
await axe(p, "a deck"); await fits(p, "a deck"); await p.evaluate(() => scrollTo(0, 0)); await shot("first"); await p.evaluate(() => document.querySelector("[data-layout=big]").scrollIntoView()); await shot("big");
await saved(() => p.select('[data-do="theme"]', "bold")); ok("another theme", await css("[data-slide]", "backgroundColor") === "rgb(255, 216, 77)" && /^@@ theme bold/.test(await md())); await axe(p, "a yellow deck");
for (const t of ["night", "paper", "forest", "plain"]) { await saved(() => p.select('[data-do="theme"]', t)); await axe(p, "the theme " + t); }

// --- in place
await piece("Tides"); await p.keyboard.press("End"); await p.keyboard.type(" and waves"); await axe(p, "a heading being changed"); await saved(() => p.keyboard.press("Enter")); ok("a heading changed in place", /# Tides and waves\n/.test(await md()), await md());
await piece("*in* one"); ok("a piece shows its Markdown while it is changed", await p.evaluate(() => document.activeElement.textContent === "*in* one")); await p.keyboard.press("Escape"); ok("and its looks again after", await until(p, () => !!document.querySelector("[data-slide] li em")));
await piece("two"); await p.keyboard.press("End"); await saved(() => p.keyboard.press("Enter")); ok("Enter adds an item", /- two\n- Another point/.test(await md()), await md());
ok("which is ready to be typed over", await until(p, () => document.activeElement.dataset.src === "Another point" && String(getSelection()) === "Another point"), await p.evaluate(() => document.activeElement.outerHTML)); await p.keyboard.type("three"); await saved(() => p.keyboard.press("Enter")).catch(() => {}); await until(p, () => /three/.test(document.querySelector("[data-deck]").innerText)); await p.evaluate(() => document.activeElement.blur()); await wait(500); await until(p, () => !/Another point/.test(document.querySelector("[data-deck]").innerText)); ok("typed, and the one that was not used is gone", /- two\n- three\n\n/.test(await md()), await md());
await piece("z"); await p.keyboard.press("End"); await p.keyboard.type("oo"); await saved(() => p.keyboard.press("Enter")); ok("a cell", /\| x \| zoo \|/.test(await md()), await md());
await p.evaluate(() => document.activeElement.blur()); await saved(() => p.click('[data-do="undo"]')); ok("undone", /\| x \| z \|/.test(await md())); await saved(() => p.click('[data-do="redo"]')); ok("and done again", /zoo/.test(await md()));

// --- slides
await saved(async () => (await under(4, "up")).click()); ok("moved up", /98%/.test(await slide(3)) && /Next/.test(await slide(4))); ok("the buttons follow it", await p.evaluate(() => document.activeElement === document.querySelectorAll("[data-under]")[2].querySelector('[data-do="up"]')));
await saved(async () => (await under(1, "add")).select("quote")); ok("a new slide", /Words worth quoting/.test(await slide(2)) && await p.evaluate(() => document.querySelectorAll("[data-slide]").length) === 6);
await saved(async () => (await under(2, "layout")).select("columns")); ok("another layout", await p.evaluate(() => document.querySelectorAll("[data-slide]")[1].querySelectorAll("[data-cols]>div").length) === 2);
await saved(async () => (await under(2, "copy")).click()); ok("a copy", await slide(2) === await slide(3)); await saved(async () => (await under(3, "delete")).click()); await saved(async () => (await under(2, "delete")).click()); ok("deleted", /Two sides/.test(await slide(2)));
await (await under(2, "text")).click(); await p.waitForSelector("dialog[open]"); ok("the whole text in a dialog", await p.evaluate(() => /^## Two sides[^]*@@ next/.test(document.querySelector("dialog textarea").value))); await axe(p, "a slide's text"); await shot("text"); await p.click("dialog textarea"); await p.keyboard.down("Control"); await p.keyboard.press("End"); await p.keyboard.up("Control"); await p.keyboard.type("\n\nA last word"); await saved(() => p.click('dialog button[value="yes"]')); ok("saved", /A last word/.test(await slide(2)), await slide(2));
await p.evaluate(() => { const d = document.querySelectorAll("[data-notes]")[1]; d.open = true; d.scrollIntoView({ block: "center" }); d.querySelector("textarea").focus(); }); await p.keyboard.type("Mind the table."); await saved(() => p.evaluate(() => document.activeElement.blur())); ok("notes", /Notes: Mind the table\./.test(await md())); await axe(p, "a deck with notes"); await shot("changed");
await saved(() => p.select('[data-do="theme"]', "ocean"));
for (const [as, magic] of [["pptx", "PK"], ["pdf", "%PDF"]]) ok("saved as " + as, (await p.evaluate(async (id, as) => (await (await fetch(`/canvas/${id}/download?as=${as}`)).text()).slice(0, 4), id, as)).startsWith(magic));

// --- presenting
await p.evaluate(() => scrollTo(0, 0)); const popup = new Promise(r => p.once("popup", r)); await p.click('[data-do="speaker"]'); const w = await Promise.race([popup, wait(5000)]);
ok("the slides fill the window", await until(p, () => !!document.querySelector("[data-on] [data-now]"))); ok("a window for the speaker", !!w); ok("a button to fill the screen while it isn't", await p.evaluate(() => document.querySelector("[data-fill]").hidden === !!document.fullscreenElement));
if (w) {
  await w.waitForSelector("[data-words]"); ok("with the notes", await until(w, () => document.querySelector("[data-words]").textContent === "Smile first."), await text(w, "[data-words]"));
  ok("this slide and the next", await until(w, () => document.querySelector("[data-now]")?.offsetWidth > 0 && document.querySelector("[data-next]")?.offsetWidth > 0)); await axe(w, "the speaker's window"); await shot("speaker", w);
  await w.evaluate(() => [...document.querySelectorAll("[data-clock] button")].find(b => b.textContent === "Next").click()); ok("they move together", await until(p, () => /Two sides/.test(document.querySelector("[data-now]").innerText)));
  await p.bringToFront(); await p.keyboard.press("ArrowRight"); ok("both ways", await until(w, () => /Slide 3 of/.test(document.querySelector("[data-clock] [role=status]").textContent))); ok("the time goes on", await until(w, () => document.querySelector("[data-clock] output").textContent > "00:00")); await shot("on");
  await p.keyboard.press("Escape"); ok("it closes at the end", await until(p, () => !document.querySelector("[data-on]")) && await (async () => { for (let i = 0; i < 50 && !w.isClosed(); i++) await wait(100); return w.isClosed(); })());
}
// One point at a time.
await p.click('[data-do="steps"]'); await p.evaluate(() => scrollTo(0, 0)); await p.click("[data-present]"); await until(p, () => !!document.querySelector("[data-on] [data-now]"));
const there = () => p.evaluate(() => { const s = document.querySelector("[data-now]"); return [document.querySelectorAll("[data-slide]").length && [...document.querySelectorAll("[data-slide]")].indexOf(s) + 1, [...s.querySelectorAll("li, table")].filter(x => getComputedStyle(x).visibility === "visible").length].join(); });
const turns = async (key, ...want) => { const got = []; for (const _ of want) { await p.keyboard.press(key); await wait(120); got.push(await there()); } return ok(`${key}: ${want.join(" ")}`, got.join(" ") === want.join(" "), got); };
await p.keyboard.press("Home"); await turns("ArrowRight", "2,0", "2,1", "2,2", "2,3", "2,4", "2,4", "3,0"); await turns("ArrowLeft", "2,4", "2,4", "2,3"); await turns("ArrowRight", "2,4"); ok("the keyboard is where the news is", await p.evaluate(() => document.activeElement.tagName === "TABLE")); await axe(p, "a slide step by step");
await p.keyboard.press("Escape"); await wait(300); ok("nothing stays hidden", await p.evaluate(() => !document.querySelector("[data-wait]") && document.querySelector('[data-do="steps"]').getAttribute("aria-pressed") === "true")); await p.click('[data-do="steps"]');
await finish();

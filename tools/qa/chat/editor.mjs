// Typing code: colours, line numbers, an editor's keys, and what is left when a tab closes.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/editor-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7), area = 'textarea[name="document"]';
const value = () => p.$eval(area, e => e.value);
const menu = async item => { if (!await has(p, item, '[data-ec="doc"]')) await click(p, "More", '[data-ec="doc"]'); await click(p, item); };
const show = async t => { if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), t); await until(p, t => document.querySelector('[data-ec="doc"] h2')?.innerText === t, t); await wait(400); };
const edit = async () => { await menu("Edit"); await p.waitForSelector(area); await wait(200); };
const caret = at => p.$eval(area, (e, at) => { const i = e.value.indexOf(at) + at.length; e.focus(); e.setSelectionRange(i, i); }, at);
const press = async (...k) => { for (const x of k.slice(0, -1)) await p.keyboard.down(x); await p.keyboard.press(k.at(-1)); for (const x of k.slice(0, -1)) await p.keyboard.up(x); await wait(80); };

const go = "package main\n\n// Add adds.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n", t = "Adder " + word;
await ask(p, `call write_document ${JSON.stringify({ name: "adder", title: t, kind: "code", lang: "go", content: go })}\nsay There.`); await show(t); await edit();
const same = () => p.evaluate(() => { const a = document.querySelector('[data-code] textarea'), k = a.previousElementSibling, x = a.getBoundingClientRect(), y = k.getBoundingClientRect(); return k.textContent.startsWith(a.value) && a.scrollWidth <= a.clientWidth && a.scrollHeight <= a.clientHeight + 1 && Math.abs(x.top - y.top) < 1 && Math.abs(x.left - y.left) < 1 && getComputedStyle(a).font === getComputedStyle(k).font; });
ok("the code has colours", await p.evaluate(() => { const i = document.querySelector("[data-ink]"); return i.querySelector('[data-t="k"]')?.textContent === "package" && i.querySelector('[data-t="c"]')?.textContent === "// Add adds." && i.querySelector('[data-t="f"]')?.textContent === "Add"; }));
ok("and numbers", await p.$eval("[data-nums]", e => e.textContent.trim().split("\n").length) === 7);
ok("what is typed lies on its colours", await same()); await axe(p, "the code editor"); await fits(p, "the code editor"); await shot("go");
await caret("int {"); await press("Enter"); await p.keyboard.type("if a < 0 {"); await press("Enter"); await p.keyboard.type('panic("é")'); await press("Enter"); await press("Shift", "Tab"); await p.keyboard.type("}");
ok("Enter and Tab keep the indentation", (await value()).includes('int {\n\tif a < 0 {\n\t\tpanic("é")\n\t}\n\treturn'), await value());
await caret("panic"); await press("Control", "/"); ok("Ctrl+/ makes a comment", (await value()).includes('\t\t// panic("é")')); await press("Control", "/"); ok("and takes it away", (await value()).includes('\t\tpanic("é")'));
await press("Control", "/"); await press("Control", "z"); ok("which can be undone", !(await value()).includes("// panic")); ok("the colours keep up", await same());
await press("Escape"); await press("Tab"); ok("Escape and Tab leaves", await p.evaluate(() => document.activeElement?.name !== "document"));
await caret("}\n\treturn"); await press("Control", "s"); await until(p, () => !document.querySelector('textarea[name="document"]')); ok("Ctrl+S saves", await until(p, () => /panic/.test(document.querySelector('[data-ec="doc"]').innerText)));

// --- a tab that closes
await edit(); await caret("package main"); await p.keyboard.type(" // unsaved" + word); await wait(700);
await p.reload({ waitUntil: "domcontentloaded" }); ok("what was typed is offered again", await until(p, () => /it wasn't saved/.test(document.querySelector('[data-ec="doc"]')?.innerText))); await axe(p, "what wasn't saved"); await shot("unsaved");
await click(p, "Go on with it"); await p.waitForSelector(area); ok("to go on with", (await value()).includes("// unsaved" + word)); await click(p, "Cancel", '[data-ec="doc"]'); await until(p, () => !document.querySelector('textarea[name="document"]')); await wait(600);
ok("Cancel means it", !/unsaved/.test(await text(p, '[data-ec="doc"]')));
await edit(); await caret("package main"); await p.keyboard.type(" // kept" + word); await wait(700); await p.reload({ waitUntil: "domcontentloaded" }); await until(p, () => /it wasn't saved/.test(document.querySelector('[data-ec="doc"]')?.innerText)); await wait(300); await click(p, "Save it now");
ok("or to save", await until(p, w => { const t = document.querySelector('[data-ec="doc"]').innerText; return t.includes("// kept" + w) && !/wasn't saved/.test(t); }, word), await text(p, '[data-ec="doc"]'));

// --- a document, typed in as it looks, with the connection gone
await p.goto(new URL("/chat", p.url()).href, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(500);
const n = "Letter " + word; await ask(p, `call write_document ${JSON.stringify({ name: "letter", title: n, content: "# Hello\n\nFirst." })}\nsay There.`); await show(n); await edit2();
async function edit2() { await menu("Edit"); await p.waitForSelector("[data-rich]"); await wait(300); }
await p.evaluate(() => { const r = document.querySelector("[data-rich] p").firstChild, s = getSelection(); s.collapse(r, r.length); }); await p.keyboard.type(" Second" + word); await p.reload({ waitUntil: "domcontentloaded" });
const offered = await until(p, w => { const t = document.querySelector('[data-ec="doc"]')?.innerText || ""; return t.includes("Second" + w) || /wasn't saved/.test(t); }, word);
if (offered && /wasn't saved/.test(await text(p, '[data-ec="doc"]'))) await click(p, "Save it now");
ok("a document keeps the last words too", await until(p, w => document.querySelector('[data-ec="doc"]')?.innerText.includes("Second" + w), word), await text(p, '[data-ec="doc"]'));
await edit2(); await click(p, "As Markdown"); await p.waitForSelector(area); ok("as Markdown its lines break, without numbers", await same() && !await p.$("[data-nums]")); await fits(p, "Markdown"); await shot("markdown");
await click(p, "Cancel", '[data-ec="doc"]');
await finish();

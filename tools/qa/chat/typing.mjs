// Finishing the message being typed: the guess in grey, and the keys.
import { ok, open, click, find, text, ask, axe, fits, finish, until, wait, phone, type, param, base, box } from "./lib.mjs";
const p = await open();
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/typing-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const guess = () => p.evaluate(() => document.querySelector('[data-ec="guess"]')?.textContent || "");
const sees = async s => { for (let i = 0; i < 50; i++) { if (await guess() === s) return [true]; await wait(100); } return [false, await guess()]; };
const keys = async s => { await p.focus('[data-ec="composer"] textarea'); await p.keyboard.type(s); };
const clear = async () => { await p.focus('[data-ec="composer"] textarea'); await p.keyboard.down("Control"); await p.keyboard.press("a"); await p.keyboard.up("Control"); await p.keyboard.press("Delete"); await wait(150); };
let calls = 0; p.on("request", r => { if (/chat\.complete/.test(r.url())) calls++; });

await clear(); await wait(1500); ok("nothing to guess in a new chat", await guess() === ""); 
await keys("Tell me"); ok("the rest of what is typed", ...await sees(" about the harbour")); await axe(p, "a guess"); await fits(p, "a guess"); await shot("new");
const at = await p.evaluate(() => { const t = document.querySelector('[data-ec="composer"] textarea').getBoundingClientRect(), g = document.querySelector('[data-ec="guess"]').getBoundingClientRect(), gap = document.querySelector('[data-ec="guess"]').previousElementSibling.getBoundingClientRect(); return [Math.abs(gap.top - t.top) < 14, g.left > gap.left + 30, Math.abs(g.top - gap.top) < 3]; });
ok("stands right behind it", at.every(Boolean), at);
const before = calls; await keys(" about"); await wait(700); ok("typing along doesn't ask again", await guess() === " the harbour" && calls === before, [await guess(), calls - before]);
await p.keyboard.press("ArrowRight"); await wait(200); ok("the arrow takes a word", await box(p) === "Tell me about the" && await guess() === " harbour", [await box(p), await guess()]);
await p.keyboard.press("Tab"); await wait(200); ok("Tab takes it all", await box(p) === "Tell me about the harbour", await box(p));
ok("and stays in the box", await p.evaluate(() => document.activeElement.name === "message" && document.activeElement.selectionStart === document.activeElement.value.length));
await keys(" now."); await wait(900); ok("a finished sentence is left alone", await guess() === "", await guess());
await clear(); await keys("Show"); await sees(" about the harbour"); await p.keyboard.press("Escape"); await wait(200); ok("Escape dismisses it", await guess() === "" && await box(p) === "Show");
await p.keyboard.press("Tab"); await wait(100); ok("and then Tab moves on as ever", await p.evaluate(() => document.activeElement.name !== "message"));
await clear(); await keys("Tell them"); await sees(" about the harbour"); for (let i = 0; i < 3; i++) await p.keyboard.press("ArrowLeft"); await p.keyboard.press("ArrowRight"); await wait(150); ok("the arrows still move in the text", await box(p) === "Tell them");
await clear(); await keys("/te"); await wait(700); ok("not in the / list", await guess() === "");

await clear(); await ask(p, "say The harbour is open all week, and there is much to see there for everyone who likes boats and birds.");
ok("the likeliest next message after a reply", ...await sees("say more about it")); await axe(p, "the next message"); await shot("next");
ok("is told to screen readers", await p.evaluate(() => { const t = document.querySelector('[data-ec="composer"] textarea'); return /say more about it\. Tab takes it/.test(document.getElementById(t.getAttribute("aria-describedby")).textContent); }));
await keys("say an"); ok("another suggestion that fits", ...await sees(" example")); await clear();
await click(p, phone ? "Tab" : "Tab", '[data-ec="composer"]').catch(() => {}); await wait(200); ok("a click takes it too", await box(p) === "say more about it", await box(p)); await clear();
await p.goto(base + "/chat?view=settings"); await wait(1200); await click(p, "Finish my messages as I type; Tab takes the suggestion"); await wait(600);
await p.goto(base + "/chat"); await wait(1200); await keys("Tell me"); await wait(1200); ok("it can be switched off", await guess() === "", await guess());
await p.goto(base + "/chat?view=settings"); await wait(1200); await click(p, "Finish my messages as I type; Tab takes the suggestion"); await wait(600);
await p.goto(base + "/chat"); await wait(1200); await clear(); await wait(2500); // drafts are kept
await finish();

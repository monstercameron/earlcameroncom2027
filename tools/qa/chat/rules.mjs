// What cells of a sheet may hold, colours that follow from them, widths,
// frozen rows, finding and replacing, and summing up.
import { ok, open, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/rules-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7);
const lines = Array.from({ length: 40 }, (_, i) => `Boat ${i + 1},${["North", "South", "East"][i % 3]},${(i * 37) % 100},${["Yes", "No"][i % 2]},${i % 4 ? "FALSE" : "TRUE"}`).join("\n");
await ask(p, `call write_document ${JSON.stringify({ name: "rules" + word, title: "Rules " + word, kind: "sheet", content: `=== Boats ===\n@@ freeze B2\n@@ width B 6\n@@ when C2:C41 >90 fill=#FFC7CE bold\n@@ scale C2:C5 #FF0000 #00FF00\n@@ list D2:D41 Yes, No, Not yet\n@@ check E2:E41\n@@ style A3 wrap border\nBoat,Pier,Catch,Paid,Home\n${lines}\n` })}\nsay done`);
if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), "Rules " + word);
await until(p, () => !!new URLSearchParams(location.search).get("a"));
const id = await param(p, "a");
await p.goto(new URL("/canvas/" + id, p.url()).href, { waitUntil: "load" });

const v = (a, k = "v") => p.evaluate((a, k) => { const c = a.charCodeAt(0) - 65, r = +a.slice(1) - 1; return document.querySelector(`[data-pane]:not([hidden]) td[data-r="${r}"][data-c="${c}"]`)?.dataset[k] ?? null; }, a, k);
const face = a => p.evaluate(a => document.querySelector(`[data-pane]:not([hidden]) td[data-r="${+a.slice(1) - 1}"][data-c="${a.charCodeAt(0) - 65}"]`)?.textContent, a);
const at = async a => { const h = await p.evaluateHandle(a => { const t = document.querySelector(`[data-pane]:not([hidden]) td[data-r="${+a.slice(1) - 1}"][data-c="${a.charCodeAt(0) - 65}"]`); t.scrollIntoView({ block: "center", inline: "center" }); return t; }, a); await wait(60); const b = await h.boundingBox(); return [b.x + b.width / 2, b.y + b.height / 2]; };
const press = async a => p.mouse.click(...await at(a));
const range = async (a, b) => { await press(a); await p.keyboard.down("Shift"); await p.mouse.click(...await at(b)); await p.keyboard.up("Shift"); };
const said = re => until(p, re => new RegExp(re).test(document.querySelector("[data-said]").textContent), re);
const saved = async fn => { await p.evaluate(() => { document.querySelector("[data-said]").textContent = ""; }); await fn(); return said("^Saved$|^Not saved"); };
const choose = (d, v) => p.select(`select[data-do="${d}"]`, v);
const yes = () => p.click('dialog button[value="yes"]');
const width = k => p.evaluate(k => Math.round(document.querySelector(`[data-pane]:not([hidden]) [data-col="${k}"]`).getBoundingClientRect().width), k);
const color = a => p.evaluate(a => getComputedStyle(document.querySelector(`td[data-r="${+a.slice(1) - 1}"][data-c="${a.charCodeAt(0) - 65}"]`)).backgroundColor, a);

// --- what the sheet came with
ok("colours that follow from the numbers", await color("C2") === "rgb(255, 0, 0)" && await color("C5") === "rgb(255, 199, 206)" === (+await v("C5") > 90), [await color("C2"), await color("C5"), await v("C5")]);
ok("a set width", await width(1) === 62, await width(1)); ok("borders and wrapped text", await v("A3", "bo") === "" && await v("A3", "wr") === "");
const spots = () => p.evaluate(() => { const y = s => { const b = document.querySelector(s).getBoundingClientRect(); return [Math.round(b.left), Math.round(b.top)]; }; return [y('td[data-r="0"][data-c="0"]'), y('td[data-r="0"][data-c="2"]'), y('td[data-r="5"][data-c="0"]')]; });
await p.evaluate(() => { document.querySelector("[data-sheet]").scrollTo(0, 0); }); const s0 = await spots(); await p.evaluate(() => { document.querySelector("[data-sheet]").scrollTo(60, 300); }); await wait(150); const s1 = await spots();
ok("the first row and column stay in view", Math.abs(s0[0][0] - s1[0][0]) < 2 && Math.abs(s0[0][1] - s1[0][1]) < 2 && Math.abs(s0[1][1] - s1[1][1]) < 2 && s1[2][1] < s0[2][1] - 200, [s0, s1]);
await axe(p, "a sheet with rules"); await fits(p, "a sheet with rules"); await shot("first");

// --- boxes and choices
ok("boxes to tick", await face("E2") === "☑" && await face("E3") === "☐"); await saved(() => press("E3")); ok("ticked", await face("E3") === "☑" && await v("E3", "f") === "TRUE");
await saved(() => p.keyboard.press("Space")); ok("and not, with the keyboard", await face("E3") === "☐" && await v("E3", "f") === "FALSE");
await press("D2"); await p.waitForSelector("[role=listbox]"); await axe(p, "the choices"); await shot("choices"); await saved(async () => { const o = await p.$("[role=listbox] li:nth-child(3)"); await o.click(); }); ok("a choice from the list", await v("D2") === "Not yet" && !(await p.$("[role=listbox]")), await v("D2"));
await p.keyboard.down("Alt"); await p.keyboard.press("ArrowDown"); await p.keyboard.up("Alt"); await p.waitForSelector("[role=listbox]"); await p.keyboard.press("ArrowUp"); await saved(() => p.keyboard.press("Enter")); ok("with the keyboard", await v("D2") === "No", await v("D2"));
await p.keyboard.type("Maybe"); await p.keyboard.press("Enter"); ok("nothing else fits", await said("isn't one of the choices") && await v("D2") === "No", await v("D2"));
await press("D2"); await p.keyboard.press("Escape"); await p.keyboard.type("yes"); await saved(() => p.keyboard.press("Tab")); ok("but it can be typed", await v("D2") === "Yes", await v("D2"));

// --- widths
if (!phone) {
  await p.evaluate(() => document.querySelector("[data-sheet]").scrollTo(0, 0)); const g = await (await p.$('[data-col="1"] [data-grip]')).boundingBox(); await saved(async () => { await p.mouse.move(g.x + 4, g.y + 8); await p.mouse.down(); await p.mouse.move(g.x + 50, g.y + 8, { steps: 4 }); await p.mouse.move(g.x + 84, g.y + 8, { steps: 4 }); await p.mouse.up(); }); ok("a column dragged wider", Math.abs(await width(1) - 142) < 3, await width(1));
  const h = await (await p.$('[data-col="1"] [data-grip]')).boundingBox(); await saved(() => p.mouse.click(h.x + 4, h.y + 8, { clickCount: 2 })); ok("two presses fit it", await width(1) < 110 && await width(1) > 40, await width(1));
}
await press("A2"); await choose("cells", "width"); await p.waitForSelector("dialog[open]"); await p.click("dialog input", { clickCount: 3 }); await p.type("dialog input", "20"); await saved(yes); ok("a width set by number", await width(0) === 174, await width(0));

// --- rules made by hand
await range("C2", "C6"); await saved(() => choose("rules", "rule-")); ok("rules taken off", await color("C2") === "rgba(0, 0, 0, 0)", await color("C2"));
await choose("rules", "when"); await p.waitForSelector("dialog[open]"); await axe(p, "a rule's questions"); await p.select('dialog [name="if"]', "<"); await p.type('dialog [name="than"]', "40"); await p.select('dialog [name="how"]', "fill=#C6EFCE color=#006100"); await shot("ask"); await saved(yes); ok("cells below 40 are green", await color("C2") === "rgb(198, 239, 206)" && await color("C4") === "rgba(0, 0, 0, 0)", [await color("C2"), await color("C4"), await v("C4")]);
await press("C2"); await p.keyboard.type("77"); await saved(() => p.keyboard.press("Enter")); ok("and it follows the number", await color("C2") === "rgba(0, 0, 0, 0)", await color("C2"));
await range("G2", "G4"); await choose("rules", "list"); await p.waitForSelector("dialog[open]"); await p.type("dialog input", "Red, Blue"); await saved(yes); await press("G2"); ok("a list made", await until(p, () => document.querySelectorAll("[role=listbox] li").length === 2)); await p.keyboard.press("Escape");
await range("F2", "F4"); await saved(() => choose("rules", "check")); ok("boxes made", await face("F4") === "☐" && await p.evaluate(() => document.querySelector('td[data-r="3"][data-c="5"]').getAttribute("role") === "checkbox"));
await saved(() => p.click('[data-do="undo"]')); ok("and undone", await face("F4") === "" && await p.evaluate(() => document.querySelector('td[data-r="3"][data-c="5"]').getAttribute("role") === "textbox"));
await press("A2"); await saved(() => choose("cells", "unfreeze")); await p.evaluate(() => document.querySelector("[data-sheet]").scrollTo(0, 300)); await wait(100); ok("all of it scrolls again", (await spots())[0][1] < s0[0][1] - 100, await spots());
await saved(() => choose("cells", "freeze1")); await p.evaluate(() => document.querySelector("[data-sheet]").scrollTo(0, 300)); await wait(100); ok("or not the first row", Math.abs((await spots())[0][1] - s0[0][1]) < 6, [await spots(), s0]);

// --- find and replace
await p.keyboard.down("Control"); await p.keyboard.press("f"); await p.keyboard.up("Control"); await p.type('[data-find] [name="find"]', "south"); ok("found", /^1 of 1[34]$/.test(await text(p, "[data-find] output")), await text(p, "[data-find] output")); await axe(p, "finding"); await shot("find");
await p.keyboard.press("Enter"); ok("the next one", /^2 of/.test(await text(p, "[data-find] output")) && await v("B6", "hit") === "", await text(p, "[data-find] output"));
await p.type('[data-find] [name="with"]', "West"); await saved(() => p.click('[data-replace="one"]')); ok("one replaced", await v("B6") === "West" && await v("B3") === "South" && await v("B9") === "South", [await v("B3"), await v("B6"), await v("B9")]);
await saved(() => p.click('[data-replace="all"]')); ok("all of them", await v("B3") === "West" && await v("B9") === "West" && /12 cells changed/.test(await text(p, "[data-find] output")), await text(p, "[data-find] output"));
await p.focus('[data-find] [name="find"]'); await p.keyboard.press("Escape"); ok("closed", await p.evaluate(() => document.querySelector("[data-find]").hidden && !document.querySelector("[data-hit]")));

// --- summing up
await range("A1", "C41"); await p.click('[data-do="pivot"]'); await p.waitForSelector("dialog[open]"); await axe(p, "the questions for a summary"); await p.select('dialog [name="rows"]', "1"); await saved(yes);
ok("summed up in a new sheet", await until(p, () => document.querySelectorAll("[data-tab]").length === 2 && document.querySelectorAll("[data-tab]")[1].ariaSelected === "true") && await v("A1") === "Pier" && await v("A2") === "East" && /^=SUMIFS/.test(await v("B2", "f")), [await v("A1"), await v("A2"), await v("B2", "f")]); await shot("pivot"); await axe(p, "a summary");
await p.reload(); await p.click("#tab0"); ok("it is all kept", await width(0) === 174 && await face("E2") === "☑");
ok("Excel has it", (await p.evaluate(async id => (await fetch(`/canvas/${id}/download?as=xlsx`)).text(), id)).startsWith("PK"));
await finish();

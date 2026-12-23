// The whiteboard in a canvas: how it is laid out, moving, writing, areas,
// arrows, drawing, keys, undo, copies, and pictures of it.
import { ok, open, ask, axe, fits, finish, until, wait, param, phone, text } from "./lib.mjs";

const p = await open("/chat");
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/board-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const word = Math.random().toString(36).slice(2, 7);
const src = [{ id: "a1", type: "area", text: "Ideas" }, { id: "a2", type: "area", text: "Risks", color: "pink" }, { id: "n1", type: "note", text: "Ask the crew", in: "a1" }, { id: "n2", type: "note", text: "Paint the hull before the autumn storms arrive, and check the ropes, the anchor and the lamps while the boat is out of the water", color: "green", in: "a1" }, { id: "n3", type: "note", text: "Rain", color: "blue", in: "a2" }, { id: "s1", type: "box", text: "Start" }, { id: "s2", type: "diamond", text: "Dry?" }, { id: "s3", type: "ellipse", text: "Sail" }, { id: "l1", type: "arrow", from: "s1", to: "s2" }, { id: "l2", type: "arrow", from: "s2", to: "s3", text: "yes" }].map(v => JSON.stringify(v)).join("\n");
await ask(p, `call write_document ${JSON.stringify({ name: "plan" + word, title: "Plan " + word, kind: "board", content: src })}\nsay done`);
if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), "Plan " + word);
await until(p, () => !!new URLSearchParams(location.search).get("a"));
const id = await param(p, "a");
ok("it opens beside the chat", await until(p, () => !!document.querySelector('[data-ec="doc"] iframe[data-canvas]'))); await wait(1200); await shot("chat");
await p.goto(new URL("/canvas/" + id, p.url()).href, { waitUntil: "load" });

const said = re => until(p, re => new RegExp(re).test(document.querySelector("[data-said]").textContent), re);
const saved = async fn => { await p.evaluate(() => { document.querySelector("[data-said]").textContent = ""; }); await fn(); return said("^Saved$|^Not saved"); };
const kept = () => p.evaluate(async id => (await (await fetch(`/canvas/${id}/download`)).text()).trim().split("\n").filter(Boolean).map(l => JSON.parse(l)), id);
const one = async t => (await kept()).find(i => i.text === t);
const at = t => p.evaluate(t => { const g = [...document.querySelectorAll("[data-board] g[data-id]")].find(g => !g.ariaLabel.startsWith("Arrow") && g.ariaLabel.includes(t)), r = g.querySelector(".edge").getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2, r.width, r.height, g.dataset.id]; }, t);
const drag = async (a, b) => { await p.mouse.move(...a); await p.mouse.down(); await p.mouse.move((a[0] + b[0]) / 2, (a[1] + b[1]) / 2, { steps: 4 }); await p.mouse.move(...b, { steps: 4 }); await p.mouse.up(); };
const press = async t => { const [x, y] = await at(t); await p.mouse.click(x, y); };
const button = d => p.click(`[data-do="${d}"]`);
const pick = (d, v) => p.select(`select[data-do="${d}"]`, v);
const hold = async (k, fn) => { await p.keyboard.down(k); await fn(); await p.keyboard.up(k); };

// --- how it looks
ok("all of it is there", await p.evaluate(() => document.querySelectorAll("[data-board] g[data-id]").length) === 10);
ok("everything has a place", (await kept()).filter(i => i.type !== "arrow").every(i => Number.isFinite(i.x) && i.w > 0));
ok("a long note is wrapped", await p.evaluate(() => [...document.querySelectorAll("g[data-id=n2] tspan")].length) > 3);
ok("it all fits in the window", await p.evaluate(() => { const b = document.querySelector("[data-board]").getBoundingClientRect(); return [...document.querySelectorAll("[data-board] g[data-id] .edge")].every(e => { const r = e.getBoundingClientRect(); return r.left >= b.left - 1 && r.right <= b.right + 1 && r.top >= b.top - 1 && r.bottom <= b.bottom + 1; }); }));
await axe(p, "a whiteboard"); await fits(p, "a whiteboard"); await shot("first");

// --- moving
const was = await one("Rain"), [x, y] = await at("Rain"); await saved(() => drag([x, y], [x + 12, y + 14])); const now = await one("Rain"); ok("a note moves", now.x > was.x && now.y > was.y && now.in === "a2", [was, now]);
const [ax, ay, aw, ah] = await at("Ask the crew"), risks = await at("Risks"); await saved(() => drag([ax, ay], [risks[0], risks[1] + risks[3] / 4])); ok("into another area", (await one("Ask the crew")).in === "a2", await one("Ask the crew"));
const before = await one("Rain"), box = await at("Risks"); await saved(() => drag([box[0], box[1] - box[3] / 2 + 6], [box[0] + 10, box[1] - box[3] / 2 + 30])); const after = await one("Rain"), area = await one("Risks"); ok("an area takes what is in it along", after.x - before.x > 0 && after.y - before.y > 0 && after.in === "a2" && area.x < after.x, [before, after]);
await saved(() => button("undo")); ok("undone", (await one("Rain")).x === before.x); await saved(() => button("redo")); ok("and done again", (await one("Rain")).x === after.x);

// --- choosing, looks, size
await press("Start"); ok("one is chosen", await p.evaluate(() => document.querySelector("g[data-id=s1]").ariaPressed === "true" && document.querySelectorAll("[data-on]").length === 1)); await axe(p, "a board with one chosen"); await shot("chosen");
await saved(() => pick("color", "orange")); ok("a colour", (await one("Start")).color === "orange");
const size = await one("Start"), grip = await p.evaluate(() => { const r = document.querySelector(".grip").getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; }); await saved(() => drag(grip, [grip[0] + 20, grip[1] + 15])); ok("a size", (await one("Start")).w > size.w && (await one("Start")).h > size.h, [size, await one("Start")]);

// --- words
await press("Start"); await p.keyboard.press("Enter"); await p.waitForSelector("[data-board] textarea"); await axe(p, "writing on a board"); await p.keyboard.type("Set off"); await saved(() => hold("Control", () => p.keyboard.press("Enter"))); ok("written on a box", !!await one("Set off")); ok("and it has the focus again", await p.evaluate(() => document.activeElement?.dataset?.id === "s1"));
await p.keyboard.press("Enter"); await p.keyboard.type("no"); await p.keyboard.press("Escape"); ok("Escape leaves it as it was", /Set off/.test(await p.evaluate(() => document.querySelector("g[data-id=s1]").ariaLabel)));

// --- adding
await saved(async () => { await pick("add", "note"); await p.waitForSelector("[data-board] textarea"); await p.keyboard.type("A new thought"); await hold("Control", () => p.keyboard.press("Enter")); }); ok("a new note", (await one("A new thought"))?.type === "note", await kept());
await button("fit"); const free = await p.evaluate(() => { const b = document.querySelector("[data-board]").getBoundingClientRect(); for (let y = b.bottom - 8; y > b.top; y -= 14) for (let x = b.left + 8; x < b.right; x += 14) if (!document.elementFromPoint(x, y)?.closest("g[data-id]") && !document.elementFromPoint(x + 4, y)?.closest("g[data-id]")) return [x, y]; });
await saved(async () => { await p.mouse.click(...free, { clickCount: 2 }); await p.waitForSelector("[data-board] textarea"); await p.keyboard.type("By hand"); await button("fit"); }); ok("by a double click too, saved on leaving it", !!await one("By hand"));
{ const [x, y] = await at("By hand"), n = (await kept()).length; await saved(async () => { await p.mouse.click(x, y, { count: 2 }); await p.waitForSelector("[data-board] textarea"); await p.keyboard.type("By hands"); await button("fit"); }); ok("a double click on a note opens that one", !!await one("By hands") && (await kept()).length === n, await kept()); await saved(async () => { const [x, y] = await at("By hands"); await p.mouse.click(x, y, { count: 2 }); await p.waitForSelector("[data-board] textarea"); await p.keyboard.type("By hand"); await button("fit"); }); }

// --- arrows
await button("fit"); await press("Rain"); await hold("Shift", () => press("By hand")); ok("two are chosen", await p.evaluate(() => document.querySelectorAll("[data-on]").length) === 2); await saved(() => button("link")); const rain = await one("Rain"), hand = await one("By hand"); ok("connected", (await kept()).some(i => i.type === "arrow" && [i.from, i.to].includes(rain.id) && [i.from, i.to].includes(hand.id)));
await button("link"); ok("it asks which", await said("Choose two things")); await press("Set off"); await saved(() => press("By hand")); const off = await one("Set off"); ok("one after the other", (await kept()).some(i => i.from === off.id && i.to === hand.id), (await kept()).filter(i => i.type === "arrow"));
await press("Dry?"); const h = await p.evaluate(() => { const r = document.querySelector(".link").getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; }), end = await at("By hand"); await saved(() => drag(h, [end[0], end[1]])); ok("or pulled", (await kept()).some(i => i.from === "s2" && i.to === hand.id));

// --- drawing
await button("pen"); ok("the pen is on", await p.evaluate(() => document.querySelector('[data-do="pen"]').ariaPressed === "true")); await saved(() => drag(free, [free[0] + 60, free[1] - 30])); ok("a line", (await kept()).some(i => i.type === "pen" && i.points.length > 3)); await button("pen");

// --- keys
await press("Sail"); const s0 = await one("Sail"); await saved(() => p.keyboard.press("ArrowRight")); ok("the arrows move it", (await one("Sail")).x === s0.x + 10); await saved(() => hold("Control", () => p.keyboard.press("d"))); ok("a copy", (await kept()).filter(i => i.text === "Sail").length === 2);
await saved(() => p.keyboard.press("Delete")); ok("deleted", (await kept()).filter(i => i.text === "Sail").length === 1); await saved(() => hold("Control", () => p.keyboard.press("z"))); ok("and back", (await kept()).filter(i => i.text === "Sail").length === 2); await saved(() => hold("Control", () => p.keyboard.press("y")));
const n = (await kept()).length; await saved(() => p.evaluate(() => { const d = new DataTransfer(); d.setData("text/plain", "- one\n- two\n3. three\n"); document.body.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); })); ok("a pasted list becomes notes", (await kept()).length === n + 3 && !!await one("three"));
await press("Set off"); await saved(() => button("delete")); ok("its arrows go with it", !(await kept()).some(i => i.from === "s1" || i.to === "s1"));

// --- looking around
const pct = () => p.evaluate(() => parseInt(document.querySelector("[data-zoom]").textContent)); const z = await pct(); await button("in"); ok("closer", await pct() > z); await button("fit"); await axe(p, "a full whiteboard"); await fits(p, "a full whiteboard"); await shot("full");
const files = await p.evaluate(async () => { const out = []; const was = URL.createObjectURL; URL.createObjectURL = b => { out.push(b); return was.call(URL, b); }; HTMLAnchorElement.prototype.click = () => {}; for (const v of ["svg", "png"]) { const s = document.querySelector('[data-do="save"]'); s.value = v; s.dispatchEvent(new Event("change", { bubbles: true })); await new Promise(r => setTimeout(r, 1500)); } return Promise.all(out.map(async b => [b.type, b.size, (await b.text()).slice(0, 4)])); });
ok("saved as a drawing and as a picture", files.some(f => f[0] === "image/svg+xml" && f[2] === "<svg") && files.some(f => f[0] === "image/png" && f[1] > 5000), files);
await p.reload(); ok("it is all kept", await until(p, () => /three/.test([...document.querySelectorAll("g[data-id]")].map(g => g.ariaLabel).join())));

// --- the model's turn
await p.goto(new URL("/chat?a=" + id, p.url()).href, { waitUntil: "domcontentloaded" }); await wait(1200); await shot("beside");
ok("what Glimmer can do with it", /Whiteboard|Plan/.test(await text(p, '[data-ec="doc"]')));
await finish();

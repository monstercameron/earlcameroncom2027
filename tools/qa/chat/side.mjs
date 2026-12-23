// The chat list: parts that fold, projects with their chats under them, and
// moving chats and projects about, by dragging and from the menus.
import { ok, open, click, find, has, text, ask, idle, axe, fits, finish, until, wait, phone, param, base } from "./lib.mjs";

const p = await open();
const id = Date.now().toString(36);
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/side-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const side = '[data-ec="chats"]', projects = '[data-ec="side-projects"]';
const list = async () => { if (phone && !await p.evaluate(() => document.querySelector('[data-ec="chat"]').dataset.drawer === "open" || getComputedStyle(document.querySelector('[data-ec="chats"]')).visibility === "visible")) { await click(p, "Chats"); await wait(400); } };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const under = name => p.evaluate(name => { const li = [...document.querySelectorAll('[data-ec="side-projects"] li')].find(x => x.querySelector("[data-project] > a")?.innerText.trim() === name); return li ? [...li.querySelectorAll('[data-ec="side-chats"] a')].map(a => a.innerText.trim()) : null; }, name);
const names = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="side-projects"] [data-project] > a')].map(a => a.innerText.trim()));
const loose = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="chats"] [data-row] [data-ec="chat-row"] > a')].map(a => a.innerText.trim())); // pinned and other chats
const eq = async (f, want) => { let got; for (let i = 0; i < 40; i++) { got = await f(); if (JSON.stringify(got) === JSON.stringify(want)) return [true]; await wait(100); } return [false, got]; };
// drag one row's link onto another, to the upper or lower part of it
const rowOf = name => p.evaluateHandle(name => [...document.querySelectorAll('[data-ec="chats"] a, [data-ec="chats"] [data-ec="fold"]')].filter(x => x.checkVisibility() && x.innerText.replace("›", "").trim() === name).at(-1), name);
const drag = async (from, to, part = 0.5) => {
  const a = (await rowOf(from)).asElement(), b = (await rowOf(to)).asElement();
  if (!a || !b) return ok(`drag ${from} to ${to}`, false, [!!a, !!b]);
  await b.evaluate(x => x.scrollIntoView({ block: "center" })); await wait(150);
  await p.evaluate(async (a, b, part) => {
    const dt = new DataTransfer(), r = b.getBoundingClientRect(), y = r.top + r.height * part, x = r.left + r.width / 2, wait = ms => new Promise(f => setTimeout(f, ms));
    const fire = (el, type, y) => el.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: dt, clientX: x, clientY: y }));
    fire(a, "dragstart", 0); await wait(50); window.took = !fire(b, "dragover", y); await wait(50); window.mark = b.closest("[data-drop]")?.dataset.drop; fire(b, "drop", y); fire(a, "dragend", y);
  }, a, b, part); await wait(500);
};
const part = async n => { await p.evaluate(n => [...document.querySelectorAll('[data-ec="chats"] h2 [data-ec="fold"]')].find(b => b.innerText.includes(n)).click(), n); await wait(300); };
const mark = () => p.evaluate(() => window.mark);

// --- chats to move
const chats = ["Ant", "Bee", "Cat", "Dog"].map(n => `${n} ${id}`), [ant, bee, cat, dog] = chats;
for (const n of ["Elk " + id, ...chats]) { // Elk stays where it is, so that there is always a heading to drag to
  await go("/chat"); await ask(p, "say hello"); await wait(300);
  await click(p, "Chat options", "header"); await click(p, "Rename"); await until(p, () => !!document.querySelector('[role="dialog"] input, dialog input'));
  await p.keyboard.down("Control"); await p.keyboard.press("a"); await p.keyboard.up("Control"); await p.keyboard.type(n); await p.keyboard.press("Enter"); await until(p, n => document.querySelector("h1").innerText === n && !document.querySelector("[role=dialog] input, dialog input"), n); await wait(400);
}
await list(); const boat = `Boat ${id}`, car = `Car ${id}`;

// --- projects
for (const n of [boat, car]) { await wait(500); await click(p, "New project", projects); await until(p, () => !!document.querySelector('[role="dialog"] input, dialog input')); await p.keyboard.type(n); await p.keyboard.press("Enter"); await until(p, (s, n) => document.querySelector(s).innerText.includes(n), projects, n); await wait(400); await list(); }
ok("new projects are on top, and open", (await names()).slice(0, 2).join() === [car, boat].join() && /No chats yet/.test(await text(p, projects)), await names());
await shot("projects"); await axe(p, "the list");

// --- into a project
await drag(ant, boat); ok("a chat is dragged into a project", ...await eq(() => under(boat), [ant])); ok("which is marked meanwhile", await mark() === "in", await mark());
ok("and is no longer among the others", !(await loose()).includes(ant), await loose());
await drag(bee, ant, 0.8); ok("or to a place in it", ...await eq(() => under(boat), [ant, bee])); ok("with a line where it goes", await mark() === "after", await mark());
await click(p, `Options for ${cat}`); await click(p, "Move to"); await click(p, boat, '[role^="menuitem"], [role="menu"]'); ok("or moved from its menu", ...await eq(() => under(boat), [cat, ant, bee]));
await axe(p, "a project with chats"); await fits(p, "a project with chats"); await shot("chats");

// --- in order
await drag(cat, bee, 0.9); ok("chats are put in order", ...await eq(() => under(boat), [ant, bee, cat]));
await drag(cat, ant, 0.1); ok("and back", ...await eq(() => under(boat), [cat, ant, bee]));
await click(p, `Options for ${cat}`, projects); ok("the first can only go down", !await has(p, "Move up", '[role="menu"]')); await click(p, "Move down", '[role="menu"]'); ok("from the menu", ...await eq(() => under(boat), [ant, cat, bee]));
await go("/chat"); await list(); ok("the order is kept", ...await eq(() => under(boat), [ant, cat, bee]));
await drag(cat, car); ok("from one project to another", ...await eq(() => under(car), [cat])); ok("not in both", ...await eq(() => under(boat), [ant, bee]));
await click(p, `Options for the project ${boat}`); await click(p, "Put the latest chats first"); ok("the latest first again", ...await eq(() => under(boat), [bee, ant]));

// --- out again
await drag(cat, "Chats"); ok("a chat is dragged out", ...await eq(() => under(car), [])); ok("to the others", (await loose()).includes(cat), await loose());

// --- pinned
for (const n of [cat, dog]) { await click(p, `Options for ${n}`); await click(p, "Pin", '[role="menu"]'); await wait(600); }
const pinned = async () => (await loose()).filter(n => [cat, dog, ant].includes(n));
ok("pinned chats", ...await eq(pinned, [dog, cat])); await drag(cat, dog, 0.1); ok("are put in order", ...await eq(pinned, [cat, dog]));
await drag(ant, dog, 0.9); ok("and one in a project is pinned by dragging", ...await eq(pinned, [cat, dog, ant])); ok("and stays in it", (await under(boat))?.includes(ant), await under(boat));
await drag(dog, "Chats"); await wait(400); await part("Pinned"); ok("the pinned ones fold", ...await eq(async () => (await pinned()), [dog])); await part("Pinned"); await shot("pinned");

// --- the order of projects
await drag(boat, car, 0.1); ok("projects are put in order", ...await eq(async () => (await names()).slice(0, 2), [boat, car]));
await click(p, `Options for the project ${boat}`); await click(p, "Move down"); ok("from the menu too", ...await eq(async () => (await names()).slice(0, 2), [car, boat]));

// --- folding
await part("Chats"); ok("the other chats fold", ...await eq(async () => (await loose()).includes(dog), false)); await part("Projects"); ok("and the projects", ...await eq(names, []));
await shot("folded"); await go("/chat"); await list(); ok("and stay so", !(await loose()).includes(dog) && (await names()).length === 0, [await loose(), await names()]);
await part("Chats"); await part("Projects"); ok("until opened", ...await eq(async () => (await loose()).includes(dog), true));
await click(p, "Chats in " + boat, projects); ok("a project folds", ...await eq(() => under(boat), [])); 
const hold = await p.evaluate(async (from, to) => { const of = n => [...document.querySelectorAll('[data-ec="chats"] a')].filter(a => a.innerText.trim() === n).at(-1), a = of(from), b = of(to), dt = new DataTransfer(), r = b.getBoundingClientRect(); a.dispatchEvent(new DragEvent("dragstart", { bubbles: true, dataTransfer: dt })); b.dispatchEvent(new DragEvent("dragover", { bubbles: true, cancelable: true, dataTransfer: dt, clientX: r.left + 9, clientY: r.top + 9 })); await new Promise(f => setTimeout(f, 1200)); a.dispatchEvent(new DragEvent("dragend", { bubbles: true, dataTransfer: dt })); return b.closest("li").querySelectorAll('[data-ec="side-chats"] a').length; }, dog, boat);
ok("and opens when a chat is held over it", hold === 2, hold);

// --- opening
await click(p, boat, projects); ok("a project opens its page", await param(p, "view") === "project"); await list(); await click(p, `Options for the project ${boat}`); await click(p, "New chat here"); await wait(500); await ask(p, "say inside"); await list();
ok("a new chat there is under it", ...await eq(async () => (await under(boat)).length, 3)); await shot("inside");
await click(p, `Options for ${dog}`); await click(p, "Move to"); await click(p, "A new project…"); await until(p, () => !!document.querySelector('[role="dialog"] input, dialog input')); await p.keyboard.type(`Egg ${id}`); await p.keyboard.press("Enter"); await list(); ok("a chat makes a project", ...await eq(() => under(`Egg ${id}`), [dog]));

// --- tidy up
for (const n of [boat, car, `Egg ${id}`]) { await list(); await click(p, `Options for the project ${n}`); await click(p, "Archive"); await wait(300); }
await list(); ok("archived projects leave the list", ...await eq(async () => (await names()).filter(n => n.includes(id)), []));
await finish();

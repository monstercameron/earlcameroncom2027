// The house style, events for the calendar, and flashcards that come back.
import { mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7), dir = mkdtempSync(join(tmpdir(), "learn-"));
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/learn-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
await (await p.createCDPSession()).send("Browser.setDownloadBehavior", { behavior: "allow", downloadPath: dir });
const saved = async re => { for (let i = 0; i < 80; i++) { const f = readdirSync(dir).find(f => re.test(f)); if (f) return readFileSync(join(dir, f), "utf8"); await wait(100); } };
const go = async path => { await p.goto(new URL(path, p.url()).href, { waitUntil: "domcontentloaded" }); await wait(700); };
const card = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="card"]')].at(-1)?.innerText || "");
const fill = (scope, label, v) => p.evaluate((scope, label, v) => { const l = [...document.querySelectorAll(scope + " label")].find(l => l.innerText.trim() === label), e = document.getElementById(l.htmlFor) || l.querySelector("input,textarea"); (Object.getOwnPropertyDescriptor(e.constructor.prototype, "value")).set.call(e, v); e.dispatchEvent(new Event("input", { bubbles: true })); e.dispatchEvent(new Event("change", { bubbles: true })); }, scope, label, v);

// --- events
await ask(p, `call show_events ${JSON.stringify({ events: [{ title: "Boat fair", start: "2027-02-01", end: "2027-02-03" }, { title: "Count " + word, start: "2027-01-05T09:00", where: "Pier 7", repeat: "weekly", remind: 30 }] })}\nsay There.`);
ok("events, the soonest first", /Count [\s\S]*Tuesday, 5 January 2027, 09:00 to 10:00, every week[\s\S]*Pier 7[\s\S]*Boat fair[\s\S]*1 February 2027 to/.test(await card()), await card());
await axe(p, "events"); await fits(p, "events"); await shot("events");
ok("a link to Google Calendar", await p.evaluate(() => [...document.querySelectorAll('[data-ec="event"] a')].every(a => a.href.startsWith("https://calendar.google.com/") && a.target === "_blank")));
await click(p, "Add all to calendar", '[data-ec="card"]'); const ics = await saved(/\.ics$/);
ok("a file for the calendar", /BEGIN:VEVENT[\s\S]*RRULE:FREQ=WEEKLY[\s\S]*TRIGGER:-PT30M[\s\S]*DTEND;VALUE=DATE:20270204/.test(ics || ""), ics);
await ask(p, `call show_events {"events":[{"title":"x","start":"soon"}]}\necho`); ok("a wrong time is told to the model", /write a time as 2027/.test(await text(p, '[data-ec="turn"]')));

// --- flashcards come back
const deck = "Knots " + word, cards = [{ front: "bowline", back: "a loop" }, { front: "hitch", back: "to a post" }, { front: "bend", back: "two ropes" }];
await ask(p, `call make_flashcards ${JSON.stringify({ title: deck, cards })}\nsay There.`); const chat = await param(p, "c");
await click(p, "I know it", '[data-ec="card"]'); await wait(300); await click(p, "Again", '[data-ec="card"]'); await wait(500);
await go("/chat?c=" + chat); await until(p, () => !!document.querySelector('[data-ec="flash"]')); ok("how far one is stays", /1 known, 2 to go/.test(await card()) && /bend/.test(await card()), await card());
await go("/chat?view=study"); await until(p, () => !!document.querySelector('[data-ec="deck"]'));
const mine = () => p.evaluate(d => document.querySelector(`[data-ec="deck"][aria-label="${d}"]`)?.innerText || "", deck), scope = `[data-ec="deck"][aria-label="${deck}"]`;
ok("the deck is under Study", /3 cards, 0 well known/.test(await mine()), await mine()); ok("and when the next is due", /comes back in|Practise the/.test(await text(p, '[data-ec="study"]')));
if (phone) ok("Study is in the menu", await p.evaluate(() => [...document.querySelectorAll('[data-ec="chats"] a')].some(a => a.innerText === "Study" || a.textContent === "Study"))); else ok("Study is in the menu", await has(p, "Study", '[data-ec="chats"]'));
await axe(p, "study"); await fits(p, "study"); await shot("study");
await click(p, "Go through all", scope); await until(p, () => !!document.querySelector('[data-ec="flash"]')); await shot("practise");
const front = () => p.$eval('[data-ec="flash"]', e => e.innerText.split("\n")[0]); const first = await front();
await p.focus('[data-ec="flash"]'); await p.keyboard.press("Enter"); await wait(150); ok("a card turns over", cards.some(c => c.front === first) && (await front()) === cards.find(c => c.front === first).back, await front());
await p.keyboard.press("ArrowRight"); await wait(400); ok("the next one", (await front()) !== first && /1 done, 2 to go/.test(await text(p, '[data-ec="study"]')), await text(p, '[data-ec="study"]'));
ok("the keys still work on it", await p.evaluate(() => document.activeElement?.dataset.ec === "flash"));
await p.keyboard.press("ArrowRight"); await wait(300); await p.keyboard.press("ArrowRight"); ok("until all are done", await until(p, () => /That's all for now/.test(document.querySelector('[data-ec="study"]').innerText))); await click(p, "Back to your decks"); await until(p, () => !!document.querySelector('[data-ec="deck"]'));
await click(p, "The cards", scope); await wait(300); ok("a card that was missed says so", /Missed 1 time/.test(await mine()), await mine());
await click(p, "Change", scope); await wait(200); await fill(scope, "Back", "a loop that holds"); await click(p, "Save the card", scope); await until(p, () => /Saved/.test(document.querySelector('[role="status"]')?.innerText || "")); await wait(600);
await click(p, "The cards", scope); await wait(300); ok("a card is changed", /a loop that holds/.test(await mine()), await mine());
await fill(scope, "Front of a new card", "splice"); await fill(scope, "Back", "woven"); await click(p, "Add the card", scope); await wait(900); ok("one is added", /4 cards/.test(await mine()), await mine());
await ask(p, "echo").catch(() => {});
await go("/chat"); await ask(p, "call read_progress {}\necho"); ok("Glimmer can see how it goes", new RegExp(deck + ": 4 cards, 3 seen").test(await text(p, '[data-ec="turn"]')), await text(p, '[data-ec="turn"]'));

// --- a quiz is remembered, and what was missed comes back
const quiz = "Lights " + word;
await ask(p, `call make_quiz ${JSON.stringify({ title: quiz, questions: [{ ask: "What does red mean?", options: ["Port", "Starboard"], answer: "Port", why: "Left is red." }, { ask: "And green?", options: ["Port", "Starboard"], answer: "Starboard", why: "Right is green." }] })}\nsay There.`); const c2 = await param(p, "c");
await click(p, "Starboard", '[data-ec="card"]'); await wait(200); await go("/chat?c=" + c2); await until(p, () => !!document.querySelector('[data-ec="card"]')); ok("an answer stays after a reload", /Question 1 of 2/.test(await card()) && /Starboard Your answer/.test(await card()), await card());
await click(p, "Next", '[data-ec="card"]'); await click(p, "Starboard", '[data-ec="card"]'); await click(p, "See how you did", '[data-ec="card"]'); ok("so does the score", /You got 1 of 2 right/.test(await card()), await card());
await click(p, "Practise the ones I missed later", '[data-ec="card"]'); ok("the missed one is a flashcard", await until(p, () => /are flashcards now/.test([...document.querySelectorAll('[data-ec="card"]')].at(-1).innerText)));
await click(p, "Practise them", '[data-ec="card"]'); await until(p, () => !!document.querySelector('[data-ec="deck"]')); ok("under Study", /1 card,/.test(await p.evaluate(q => document.querySelector(`[data-ec="deck"][aria-label="${q}"]`)?.innerText || "", quiz)));
for (const d of [deck, quiz]) { const s = `[data-ec="deck"][aria-label="${d}"]`; await click(p, "Delete", s); await wait(200); await p.evaluate(s => [...document.querySelectorAll(s + ' [role="group"] button')].find(b => /Delete|Yes/.test(b.innerText)).click(), s); await until(p, s => !document.querySelector(s), s); }
ok("decks can be deleted", !(await text(p)).includes(deck));

// --- the house style
await go("/chat?view=settings"); await until(p, () => !!document.querySelector('[data-ec="house"]')); const house = '[data-ec="house"]';
const logo = join(dir, "logo.png"); writeFileSync(logo, Buffer.from(await p.evaluate(() => { const e = document.createElement("canvas"); e.width = 120; e.height = 40; const x = e.getContext("2d"); x.fillStyle = "#d00"; x.fillRect(0, 0, 60, 40); return e.toDataURL().split(",")[1]; }), "base64"));
await p.$eval(house, e => e.scrollIntoView()); await fill(house, "Whose style it is", "Pier 7"); await fill(house, "Rules", "Say boat, not vessel."); await fill(house, "Accent", "#ffd84d"); await fill(house, "Text", "#fefefe");
await click(p, "Save the house style", house); ok("text that can't be read is refused", await until(p, () => /can't be read well/.test(document.body.innerText)));
await fill(house, "Text", "#102030"); await (await p.$(house + " input[type=file]")).uploadFile(logo); await until(p, () => !!document.querySelector('[data-ec="house"] img'));
await click(p, "Save the house style", house); ok("the house style is saved", await until(p, () => /The house style is saved/.test(document.body.innerText))); await wait(500); await axe(p, "house style"); await fits(p, "house style"); await shot("house");
await go("/chat"); await ask(p, "echo"); ok("Glimmer is told of it", /# House style[\s\S]*#FFD84D[\s\S]*Say boat, not vessel/.test(await text(p, '[data-ec="turn"]')), (await text(p, '[data-ec="turn"]')).slice(0, 300));
await ask(p, `call write_document ${JSON.stringify({ name: "deck" + word, title: "Deck " + word, kind: "slides", content: "@@ theme house\n@@ layout title\n# Catch\n\nMay\n---\n# Fish\n\n- [One](https://example.com)\n- Two\n---\n@@ layout section\n# End" })}\nsay There.`);
await until(p, t => document.querySelector('[data-ec="doc"] h2')?.innerText === t || [...document.querySelectorAll('[data-ec="turn"] button')].some(b => b.innerText.startsWith(t)), "Deck " + word); if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), "Deck " + word); await wait(800);
const id = await param(p, "a"); await p.goto(new URL("/canvas/" + id, p.url()).href, { waitUntil: "load" }); await wait(400);
const look = await p.evaluate(() => { const s = [...document.querySelectorAll("[data-slide]")], c = getComputedStyle; return { font: c(s[1]).fontFamily, after: c(s[0], "::after").backgroundImage.slice(0, 26), none: c(s[2], "::after").content, bg: c(s[2]).backgroundColor, ink: c(s[1]).color, options: [...document.querySelector('[data-do="theme"]').options].map(o => o.value) }; });
ok("slides take it on", /Calibri/.test(look.font) && look.after === 'url("data:image/png;base64' && look.none === "none" && look.bg === "rgb(255, 216, 77)" && look.ink === "rgb(16, 32, 48)" && look.options.includes("house"), look); await axe(p, "a deck in the house style"); await shot("deck");
for (const [as, magic] of [["pptx", "PK"], ["pdf", "%PDF"]]) ok("saved as " + as, (await p.evaluate(async (id, as) => (await (await fetch(`/canvas/${id}/download?as=${as}`)).text()).slice(0, 4), id, as)).startsWith(magic));
await go("/chat"); await ask(p, `call show_app {"title":"Tip","html":"<button class=\\"main\\">Go</button><a href=\\"#\\">x</a>"}\nsay There.`); await wait(1200);
let accent = ""; for (const f of p.frames()) accent ||= await f.evaluate(() => /light-dark\(#[0-9A-F]{6},#[0-9A-F]{6}\)/.exec([...document.querySelectorAll("style")].map(s => s.textContent).join("\n").split("--on-accent:light-dark").at(-2)?.slice(-60) || "")?.[0] || "").catch(() => ""); ok("small apps take the colour on", /light-dark\(#/.test(accent), accent); await shot("app");
await go("/chat?view=settings"); await until(p, () => !!document.querySelector('[data-ec="house"]')); await click(p, "Stop using it", house); ok("and it can be taken off", await until(p, () => /There is no house style now/.test(document.body.innerText)));
await finish();

// The owner's calendar and mail through a stand-in for Google, and the
// library of documents.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, param, phone, base, browser, idle } from "./lib.mjs";

const p = await open("/chat"), stand = process.env.CONNECTOR || "http://127.0.0.1:8798";
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/agenda-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(1200); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const field = async (label, v) => { const e = await p.evaluateHandle(l => [...document.querySelectorAll("input,textarea")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim() === l).at(-1), label); await e.asElement().click({ clickCount: 3 }); await e.asElement().type(v); };
const signIn = async () => { // Google's page opens in a tab of its own, and comes back there
  await click(p, "Sign in to Google", '[data-ec="google"]').catch(() => {}); await until(p, () => /Open Google's page/.test(document.body.innerText));
  const tab = new Promise(r => browser.once("targetcreated", async t => r(await t.page()))); await click(p, "Open Google's page"); const q = await tab; await until(q, () => /signed in|didn't work/.test(document.body?.innerText)); const said = await q.evaluate(() => document.body.innerText); await q.close(); return said;
};
await fetch(stand + "/google-back");

// --- before it is connected
await go("/chat?view=settings");
if (await has(p, "Sign out of Google")) { await click(p, "Sign out of Google"); await sees(/Signed out of Google/); }
await go("/chat?view=calendar"); ok("the calendar says that it isn't connected", await sees(/isn't connected yet/, '[data-ec="calendar"]'));
await go("/chat?view=settings"); await p.evaluate(() => document.querySelector('[data-ec="google"]').scrollIntoView()); await axe(p, "setting up Google"); await fits(p, "setting up Google"); await shot("setup");
if (!await has(p, "Save", '[data-ec="google"]')) await click(p, "The Google client", '[data-ec="google"]');
ok("it says which address Google needs", (await text(p, '[data-ec="google"]')).includes(base + "/chat/oauth"));
await field("Google client ID", "nonsense"); await click(p, "Save", '[data-ec="google"]'); ok("a wrong ID is told", await sees(/ends in \.apps\.googleusercontent\.com\./, '[role="alert"]'), (await text(p, '[role="alert"]')));
await field("Google client ID", "1234-boat.apps.googleusercontent.com"); await field("Google client secret", "sea-salt"); await click(p, "Save", '[data-ec="google"]'); ok("the client is saved", await sees(/One step is left|Saved\. Now sign in/)); await until(p, () => /Sign in to Google/.test(document.querySelector('[data-ec="google"]').innerText));
ok("its secret doesn't come back", !(await p.content()).includes("sea-salt") && !(await p.evaluate(() => [...document.querySelectorAll("input")].map(i => i.value).join())).includes("sea-salt"));
const said = await signIn(); ok("signing in works", /You're signed in/.test(said), said); ok("and the page notices by itself", await sees(/Your calendar and your mail are connected as skipper@example\.com/, '[data-ec="google"]')); await shot("connected"); await axe(p, "connected to Google");

// --- the calendar page
await go("/chat?view=calendar"); ok("the coming week is there", await sees(/Dentist/, '[data-ec="calendar"]') && await sees(/Tomorrow[^]*Standup with the crew/, '[data-ec="calendar"]')); const page = await text(p, '[data-ec="calendar"]');
ok("with places, people, clashes and invitations", /12 Harbour Street/.test(page) && /Ana Reyes/.test(page) && /At the same time: Dentist and Call about the mast/.test(page) && /haven't answered/.test(page) && /Family/.test(page), page);
ok("but not what was declined, cancelled or is on a calendar that is off", !/Said no|Home\b|Haul out/.test(page)); ok("each event once", page.split("\n").filter(l => l.trim() === "Dentist").length === 1, page);
ok("days have their number of events", await p.evaluate(() => [...document.querySelectorAll('[role="grid"] td, [role="gridcell"]')].some(d => /, [2-9]\d* events|, 1\d events/.test(d.ariaLabel || "")))); await axe(p, "the calendar"); await fits(p, "the calendar"); await shot("calendar");
const later = new Date(Date.now() + 20 * 864e5), key = `${later.getFullYear()}-${String(later.getMonth() + 1).padStart(2, "0")}`; if (later.getMonth() !== new Date().getMonth()) await click(p, "Next month"); await wait(300);
await p.evaluate(n => [...document.querySelectorAll('[role="grid"] td')].find(d => d.dataset.out === "false" && d.firstChild.textContent === n).click(), String(later.getDate())); ok("another day shows its own week", await sees(/Haul out/, '[data-ec="calendar"]') && !/Dentist/.test(await text(p, '[data-ec="calendar"]')), key);
await click(p, "Today"); ok("and back", await sees(/Dentist/, '[data-ec="calendar"]'));
await click(p, "How does my week look coming up?"); ok("a button asks about the week in a new chat", await sees(/How does my week look coming up\?/, '[data-ec="turn"]') && !!await param(p, "c") && !await param(p, "view")); await idle(p);
await go("/chat?view=calendar"); await sees(/Dentist/, '[data-ec="calendar"]'); await click(p, "How does my week look coming up?"); ok("again, with that chat behind it", await until(p, () => document.querySelectorAll('[data-ec="turn"]').length === 2 && !document.querySelector('[data-ec="live"]')), await text(p, '[data-ec="turn"]'));

// --- in a chat
await go("/chat"); await ask(p, `call read_calendar {}\ncall search_mail {"query":"newer_than:14d (booking OR offer)"}\ncall read_mail {"id":"t2"}\nsay The mast has an offer [2], and dinner is booked [1].`);
ok("a reply shows the days as a card", await sees(/Dentist/, '[data-ec="card"]')); const card = await text(p, '[data-ec="card"]'); ok("with the free days named", /Nothing on: /.test(card), card);
ok("mail is cited", await until(p, () => [...document.querySelectorAll('[data-ec="turn"] a')].some(a => a.href === "https://mail.google.com/mail/#all/t1")), await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] a')].map(a => a.href))); await axe(p, "a week in a reply"); await fits(p, "a week in a reply"); await shot("reply");
await click(p, "Open the calendar"); ok("the card leads to the calendar", await sees(/Tomorrow/, '[data-ec="calendar"]'));

// --- lockdown, and a sign-in that ends
const lock = async () => { await go("/chat?view=settings"); await p.evaluate(() => [...document.querySelectorAll('[role="switch"]')].find(x => /^Lockdown/.test((x.closest("label") || x.parentNode).innerText || x.ariaLabel)).click()); await sees(/Lockdown is (on|off)\./); };
await lock(); await go("/chat?view=calendar"); ok("lockdown keeps it from Google", await sees(/lockdown is on/i, '[data-ec="calendar"]')); await lock();
await fetch(stand + "/google-end"); await go("/chat?view=calendar"); ok("a sign-in that ended is told", await sees(/sign-in to Google has ended/, '[data-ec="calendar"]')); await go("/chat?view=settings"); ok("also in the settings", await sees(/has ended\. Sign in again/, '[data-ec="google"]')); await fetch(stand + "/google-back");
ok("and can be made again", /You're signed in/.test(await signIn()) && await sees(/are connected as/, '[data-ec="google"]'));

// --- the library
const word = Math.random().toString(36).slice(2, 7); await go("/chat"); const up = await p.evaluateHandle(() => document.querySelector('[data-ec="composer"] input[type=file]'));
if (up.asElement()) { const { writeFileSync } = await import("node:fs"), { tmpdir } = await import("node:os"), f = `${tmpdir()}/engine-${word}.txt`; writeFileSync(f, `The engine ${word} takes 5W-40 oil.`); await up.asElement().uploadFile(f); await sees(new RegExp(`engine-${word}`)); await wait(500); await ask(p, "say Got it."); }
await go("/chat?view=files"); ok("files have a library", await sees(/Library/, '[data-ec="library"]')); await click(p, "Put a file in the library"); await until(p, () => !!document.querySelector('dialog[open] [name="find-file"], [role="dialog"] [name="find-file"]')); await click(p, `Put in engine-${word}.txt`);
ok("a file goes in", await sees(new RegExp(`engine-${word}\\.txt`), '[data-ec="library"]')); await p.keyboard.press("Escape"); await wait(400); ok("and is ready after a while", await until(p, w => { const l = [...document.querySelectorAll('[data-ec="library"] li')].find(x => x.innerText.includes(w)); return l && !/Being read/.test(l.innerText); }, word)); await axe(p, "the library"); await fits(p, "the library"); await shot("library");
await go("/chat"); await ask(p, `call search_library {"query":"engine ${word}"}\nsay It takes 5W-40 [1].`); ok("a reply cites it", await until(p, () => [...document.querySelectorAll('[data-ec="turn"] a')].some(a => a.pathname.startsWith("/chat/file/") && /page 2/.test(a.innerText + a.title + a.ariaLabel + document.body.innerText))));
await go("/chat?view=files"); await sees(new RegExp(word), '[data-ec="library"]'); await click(p, `Take out engine-${word}.txt`); ok("and it can be taken out", await sees(/is out of the library/) && await until(p, w => !document.querySelector('[data-ec="library"]').innerText.includes(w), word));
await finish();

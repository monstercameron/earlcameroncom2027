// A reply while it is written: adding to it, having it answer now, long jobs
// with a list of steps, and only some sites. Also when messages were sent,
// where the owner is, and the memories behind a reply.
import { ok, open, click, has, text, ask, idle, axe, fits, finish, until, wait, phone, base, send, size } from "./lib.mjs";

const p = await open("/chat"), id = Date.now().toString(36), dlg = '[role="dialog"], dialog[open]', live = '[data-ec="live"]';
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/steer-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const field = async (label, v) => {
  const e = await p.evaluateHandle(l => [...document.querySelectorAll("input, textarea")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim().startsWith(l)).at(-1), label);
  if (!e.asElement()) return ok(`a field “${label}”`, false);
  await e.asElement().click(); await e.evaluate(x => x.select()); await p.keyboard.press("Backspace"); if (v) await e.asElement().type(v);
};

// --- adding to a reply
await send(p, "say Starting on it.\nwords 900"); await sees(/word20/, live);
await send(p, `say Turned to ${id}.`); ok("a message waits", await until(p, () => !!document.querySelector('[data-ec="waiting"]')));
ok("and can be added to this reply", await has(p, "Add to this reply")); await shot("waiting"); await fits(p, "a waiting message"); await axe(p, "a waiting message");
await click(p, "Add to this reply"); ok("it shows in the reply", await sees(new RegExp(`Turned to ${id}`), '[data-ec="added"]')); await idle(p); await wait(500);
ok("the reply goes on from there", await sees(new RegExp(`word20[\\s\\S]*Turned to ${id}\\.[\\s\\S]*Turned to ${id}\\.`), '[data-ec="turn"]')); ok("it is one reply", await size(p) === 2, await size(p));
ok("and it didn't finish the old one", !(await text(p, '[data-ec="turn"]')).includes("word900")); ok("nothing waits", !await p.$('[data-ec="waiting"]')); await shot("added"); await axe(p, "something added");
await p.reload(); await sees(/Turned/); ok("it is kept", (await p.$$('[data-ec="added"]')).length === 1);
await ask(p, "echo"); const seen = await text(p, '[data-ec="md"]'); ok("the model knows when it was said", seen.includes("Earl adds this") && /\(Sent \w+day, \w+ \d+, \d{4} at \d\d:\d\d\)/.test(seen), seen.slice(-500));

// --- answering now
await go("/chat"); await send(p, "think Let me see.\npause 40\nsay Too late."); await sees(/Think/, live);
ok("it can be told to answer", await until(p, () => [...document.querySelectorAll('[data-ec="live"] button')].some(b => b.innerText.trim() === "Answer now"))); await shot("hurry");
await click(p, "Answer now"); ok("and does", await sees(/Here is what I have\./, '[data-ec="turn"]')); await idle(p);

// --- a long job
const steps = (...d) => `call plan_work ${JSON.stringify({ steps: ["Read the notes", "Write the draft", "Check the draft against the notes and put right what differs"].map((text, i) => ({ text, done: !!d[i] })) })}`;
await go("/chat"); await click(p, "Options", '[data-ec="composer"]'); await click(p, "Long job"); await p.keyboard.press("Escape"); await wait(200);
ok("a long job is set", await has(p, "Long job", '[data-ec="composer"]')); await fits(p, "a long job");
await send(p, [steps(1), "pause 3", steps(1, 1), "pause 4", steps(1, 1, 1), "say All done."].join("\n"));
ok("its steps show", await sees(/1 step of 3 done/, '[data-ec="todo"]'), await text(p, '[data-ec="todo"]')); await shot("job"); await axe(p, "a long job");
ok("and are ticked off", await sees(/2 steps of 3 done/, '[data-ec="todo"]')); await idle(p);
ok("a finished job keeps its list", await sees(/3 of 3 steps done/, '[data-ec="turn"]')); await click(p, "3 of 3 steps done"); ok("which unfolds", await sees(/Write the draft/, '[data-ec="turn"]'));
ok("the message says what it was", (await text(p, '[data-ec="turn"]')).includes("Long job")); await shot("job-done"); await axe(p, "a finished job");
ok("the next message is as usual", !await has(p, "Long job", '[data-ec="composer"]'));

// --- out of steps
await go("/chat"); await ask(p, [...Array(16)].map((_, i) => `call time_in {"place":"Europe/${i % 2 ? "Rome" : "Madrid"}"}`).join("\n") + "\nsay Finished.");
ok("a reply that ran out says so", await sees(/used all the steps/)); await shot("spent");
await click(p, "Carry on"); ok("and carries on", await until(p, () => !!document.querySelector('article[aria-setsize="4"]'))); await idle(p);

// --- only some sites
const sites = async v => { await go("/chat"); await click(p, "Options", '[data-ec="composer"]'); await click(p, "Only some sites…"); await field("Sites", v); };
await sites("https://www.nature.com/news\ngo.dev"); await axe(p, "choosing sites"); await shot("sites"); await click(p, "Use these", dlg);
ok("the sites are set", await has(p, "Only 2 sites", '[data-ec="composer"]')); await ask(p, 'call read_page {"url":"https://example.com/"}\nsay Tried.');
ok("others are refused", await sees(/Only 2 sites/, '[data-ec="turn"]') && await sees(/didn't work/, '[data-ec="turn"]'));
await sites("whatever"); await click(p, "Use these", dlg); await send(p, "say x"); ok("nonsense isn't a site", await sees(/such as nature\.com/, '[role="alert"]')); await click(p, "Only whatever", '[data-ec="composer"]');

// --- a page that nobody asked for
const far = 'call read_page {"url":"https://example\\u002enet/x"}\nsay Went on.', card = '[aria-label="Glimmer needs your word"]';
await go("/chat"); await send(p, far); ok("a page nobody asked for needs a word", await until(p, s => /open a page at example\.net/.test(document.querySelector(s)?.innerText || ""), card), await text(p, '[data-ec="turn"]')); await axe(p, "asking to open a page"); await fits(p, "asking to open a page"); await shot("open");
await click(p, "Don't open it", card); await idle(p); ok("without it the reply goes on", await sees(/Went on\./, '[data-ec="turn"]') && !await p.$(card));
await send(p, far); await until(p, s => !!document.querySelector(s), card); await click(p, "Always allow this site", card); await idle(p); await send(p, far); await wait(1500); await idle(p); ok("asked once, if always", !await p.$(card));
await go("/chat?view=settings"); ok("Settings list it", await sees(/example\.net/)); await p.evaluate(() => [...document.querySelectorAll("li")].find(l => /^example\.net/.test(l.innerText)).querySelector("button").click()); ok("and can take it back", await until(p, () => ![...document.querySelectorAll("li")].some(l => /^example\.net/.test(l.innerText))));

// --- where the owner is
await go("/chat?view=settings"); await click(p, "Use where this device is"); ok("a browser that won't say", await sees(/isn't letting this site know|couldn't find out|can't tell/, '[role="alert"]'));
await field("Where you are", "Lisbon"); await shot("place"); await click(p, "Save instructions"); await sees(/Saved\./);
await go("/chat"); await ask(p, "echo"); ok("the model knows the town", await sees(/They are in Lisbon/, '[data-ec="md"]'));
await go("/chat?view=settings"); await field("Where you are", ""); await click(p, "Save instructions"); await sees(/Saved\./);

// --- what it remembered
await go("/chat"); await ask(p, `call remember {"fact":"The boat ${id} is painted turquoise"}\nsay Noted.`); await go("/chat"); await ask(p, `say The boat ${id} is turquoise.`);
await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] button')].filter(b => /^more/i.test(b.ariaLabel || "")).at(-1)?.click()); await wait(350); await click(p, "What this reply used");
ok("a reply says which facts fit", await sees(new RegExp(`boat ${id} is painted`), '[data-ec="used-facts"]')); await shot("facts"); await axe(p, "the facts");
await p.evaluate(id => [...document.querySelectorAll('[data-ec="used-facts"] li')].filter(l => l.innerText.includes(id)).forEach(l => [...l.querySelectorAll("button")].find(b => b.innerText === "Forget").click()), id); ok("and they can be forgotten there", await sees(/Forgotten\./, '[data-ec="used-facts"]'));
await go("/chat"); await ask(p, "echo"); ok("for good", !(await text(p, '[data-ec="md"]')).includes(`${id} is painted`));
await finish();

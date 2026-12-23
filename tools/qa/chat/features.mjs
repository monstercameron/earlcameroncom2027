// The title menu, sharing, suggestions, the "/" and "@" lists, contents,
// locks, projects, search, many chats at once, settings and voice.
import { ok, open, click, find, has, text, box, type, send, ask, idle, turns, param, axe, fits, finish, until, wait, phone, base, browserSpeech } from "./lib.mjs";

const p = await open();
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const list = async () => { if (phone) { await click(p, "Chats"); await wait(400); } };
const press = async (...ks) => { for (const k of ks.slice(0, -1)) await p.keyboard.down(k); await p.keyboard.press(ks.at(-1)); for (const k of ks.slice(0, -1).reverse()) await p.keyboard.up(k); await wait(300); };
const key = async k => { await p.focus('[data-ec="composer"] textarea'); await p.keyboard.press(k); await wait(200); };
const word = "zebra" + Date.now().toString(36);

// --- a new chat offers something to say, and a reply what to say next
ok("ideas for a new chat", await until(p, () => document.querySelectorAll('[data-ec="ideas"] button').length >= 4), await text(p, '[data-ec="thread"]'));
await axe(p, "a new chat"); await fits(p, "a new chat"); await shot("new");
await ask(p, `say The first answer about ${word}, which goes on for long enough that there is something to say about it afterwards.`);
const a = await param(p, "c");
ok("what to say next", await until(p, () => document.querySelectorAll('[data-ec="ideas"] button').length === 3), await text(p, '[data-ec="thread"]'));
await shot("next");
await click(p, "say an example"); await until(p, () => document.querySelectorAll('[data-ec="turn"]').length === 4); await idle(p);
ok("a suggestion is sent", (await turns(p)).includes("say an example"), await turns(p));
ok("messages say when", await p.evaluate(() => document.querySelectorAll('[data-ec="turn"] time').length === 4));

// --- the title's menu
await click(p, "Chat options", "header"); await click(p, "Rename");
await until(p, () => !!document.querySelector('[role="dialog"] input, dialog input'));
await press("Control", "a"); await p.keyboard.type("Renamed " + word); await p.keyboard.press("Enter");
ok("rename from the title", await until(p, w => document.querySelector("h1").innerText === "Renamed " + w, word), await text(p, "h1"));
await click(p, "Chat options", "header"); await click(p, "Contents");
ok("the contents list my messages", await until(p, () => /say an example/.test(document.querySelector('[role="dialog"], dialog[open]')?.innerText || "")), await text(p, "dialog"));
await axe(p, "contents"); await shot("contents");
await p.evaluate(() => document.querySelector('[role="dialog"] ol button').click());
ok("and go to them", await until(p, () => !!new URLSearchParams(location.search).get("m") && !document.querySelector('[role="dialog"]')));

// --- the lists that open while typing
await type(p, "/"); ok("/ lists actions", await until(p, () => document.querySelectorAll('[data-ec="slash"] [role="option"]').length > 3));
await axe(p, "the / list"); await shot("slash");
await key("ArrowDown"); await key("ArrowDown");
ok("arrows move", await p.evaluate(() => { const l = [...document.querySelectorAll('[data-ec="slash"] [role="option"]')]; return l.findIndex(x => x.ariaSelected === "true") === 2 && document.querySelector('[data-ec="composer"] textarea').getAttribute("aria-activedescendant") === l[2].id; }));
await key("Escape"); ok("Escape closes it", await until(p, () => !document.querySelector('[data-ec="slash"]')));
await type(p, "/short"); await key("Enter");
ok("and it runs what is picked", await until(p, () => /Ctrl Shift O/.test(document.querySelector('[role="dialog"], dialog[open]')?.innerText || "")));
await p.keyboard.press("Escape"); await wait(400);
await type(p, "/temporary"); ok("/ filters", await until(p, () => document.querySelectorAll(`[data-ec="slash"] [role="option"]`).length === 1));

// --- stopping and editing from the keyboard
await type(p, ""); await send(p, "pause 30\nsay never"); await until(p, () => !!document.querySelector('[data-ec="live"]'));
await key("Escape"); ok("Escape stops a reply", await until(p, () => !document.querySelector('[data-ec="live"]')));
await wait(900); await p.focus('[data-ec="composer"] textarea'); await key("ArrowUp");
ok("the up arrow edits my last message", await until(p, () => document.querySelector('textarea[name="edit"]')?.value.startsWith("pause 30")), [await p.evaluate(() => [document.querySelector(`[data-ec="composer"]`).innerText, document.querySelector(`[data-ec="composer"] textarea`).value, document.activeElement.outerHTML.slice(0, 120), document.querySelector(`textarea[name="edit"]`)?.value, location.search]), process.env.SHOTS && await p.screenshot({ path: process.env.SHOTS + "/up2.png" }) && 1]);
const [pick] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), p.evaluate(() => document.querySelector('[data-ec="turn"] input[type="file"]').click())]);
await pick.accept([new URL("../package.json", import.meta.url).pathname]);
ok("a file is added while editing", await until(p, () => /package\.json/.test(document.querySelector('[data-ec="turn"] textarea')?.closest('[data-ec="turn"]').innerText || "")));
await p.focus('textarea[name="edit"]'); await press("Control", "a"); await p.keyboard.type("say edited with a file"); await p.keyboard.press("Enter");
await until(p, () => /edited with a file/.test([...document.querySelectorAll('[data-ec="turn"] [data-ec="md"]')].at(-1)?.innerText || "")); await idle(p);
ok("and sent with it", /package\.json/.test(await text(p, '[data-ec="turn"]')), await turns(p));

// --- the way back to the latest
await ask(p, "words 900");
await p.evaluate(() => { document.querySelector('[aria-label="Conversation"]').scrollTop = 0; }); await wait(300);
await click(p, "Go to the latest");
ok("back at the end", await until(p, () => { const s = document.querySelector('[aria-label="Conversation"]'); return s.scrollHeight - s.scrollTop - s.clientHeight < 60; }));

// --- sharing
await click(p, "Share", "header"); await until(p, () => /public link/.test(document.body.innerText)); await wait(300);
await axe(p, "the share panel"); await shot("share");
await click(p, "Make a public link");
ok("a public link", await until(p, () => /\/share\//.test(document.body.innerText)));
const url = (await p.evaluate(() => document.body.innerText.match(/https?:\S+\/share\/\S+/)?.[0]));
ok("opens for anyone", (await (await fetch(url.replace(/^https?:\/\/[^/]+/, base))).text()).includes(word));
await click(p, "Stop sharing"); await until(p, () => /Make a public link/.test(document.body.innerText));
ok("until it is stopped", (await fetch(url.replace(/^https?:\/\/[^/]+/, base))).status === 404);
await p.keyboard.press("Escape"); await wait(300);

// --- canvases at hand
await ask(p, `call write_document {"name":"${word}","title":"Notes ${word}","kind":"markdown","content":"# Notes\\n\\nThe owl ${word} sleeps."}\nsay done`);
await type(p, "Look at @Notes " + word);
ok("@ finds a canvas", await until(p, w => [...document.querySelectorAll('[data-ec="slash"] [role="option"]')].some(x => x.innerText.includes("Notes " + w)), word));
await key("Enter");
ok("and attaches it", await until(p, w => document.querySelector('[data-ec="composer"]').innerText.includes("Notes " + w + ".md"), word), await text(p, '[data-ec="composer"]'));
await type(p, "echo"); await key("Enter"); await until(p, () => /effort:/.test([...document.querySelectorAll('[data-ec="turn"] [data-ec="md"]')].at(-1)?.innerText || ""));
ok("so the model reads it", (await text(p, '[data-ec="turn"] [data-ec="md"]')).includes(`file name=\\"Notes ${word}.md`), "");

// --- searching everything
await p.goto(base + "/chat?view=search&s=" + word, { waitUntil: "domcontentloaded" });
ok("search finds the chat, messages and canvas", await until(p, () => ["Chats", "Messages", "Canvases"].every(h => [...document.querySelectorAll("main h2")].some(x => x.innerText === h))), await text(p, "main"));
ok("what matched is marked", await p.evaluate(w => [...document.querySelectorAll("main mark")].some(m => m.innerText.includes(w)), word));
await axe(p, "search"); await fits(p, "search"); await shot("search");
await p.evaluate(() => [...document.querySelectorAll("main section")].find(s => s.querySelector("h2").innerText === "Messages").querySelector("a").click());
ok("a match opens at its message", await until(p, a => new URLSearchParams(location.search).get("c") === a && !!new URLSearchParams(location.search).get("m"), a));

// --- projects
await p.goto(base + "/chat?view=projects", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector("main details, main [data-fw] , main h2, main p")); await wait(600);
if (!await p.evaluate(() => !!document.querySelector('main input[name="name"]')?.checkVisibility())) await click(p, "New project", "main");
await p.focus('main input[name="name"]'); await p.keyboard.type("Project " + word);
await p.focus('main input[name="what-it\'s-for"]'); await p.keyboard.type("Testing");
await click(p, "Save project", "main");
ok("a project has its own page", await until(p, w => new URLSearchParams(location.search).get("view") === "project" && document.querySelector("main h2")?.innerText.includes("Project " + w), word), await text(p, "main"));
await axe(p, "a project"); await fits(p, "a project"); await shot("project");
await click(p, "Pin to the top", "main"); await list();
ok("it is pinned to the list", await until(p, w => [...document.querySelectorAll('[data-ec="chats"] [data-ec="chat-row"]')].some(x => x.innerText.includes("Project " + w)), word));
await p.goto(base + "/chat?c=" + a, { waitUntil: "domcontentloaded" }); await idle(p);
await click(p, "Chat options", "header"); await click(p, "Move to"); await click(p, "Project " + word); await wait(500);
await p.goto(base + "/chat?view=projects", { waitUntil: "domcontentloaded" });
ok("a chat moves into it", await until(p, w => [...document.querySelectorAll("main section")].some(s => s.innerText.includes("Project " + w) && s.innerText.includes("1 chat")), word), await text(p, "main"));

// --- locked chats
await p.goto(base + "/chat?c=" + a, { waitUntil: "domcontentloaded" }); await idle(p);
await click(p, "Chat options", "header"); await click(p, "Lock"); await wait(700);
await p.goto(base + "/chat?c=" + a, { waitUntil: "domcontentloaded" });
ok("a locked chat asks for the password", await until(p, () => /This chat is locked/.test(document.body.innerText)), await text(p, "main"));
ok("and isn't found", !/Renamed/.test(await (async () => { await p.goto(base + "/chat?view=search&s=" + word, { waitUntil: "domcontentloaded" }); await wait(1500); return text(p, "main"); })()));
await p.goto(base + "/chat?c=" + a, { waitUntil: "domcontentloaded" }); await click(p, "Unlock it");
await until(p, () => document.activeElement?.type === "password"); await axe(p, "unlocking");
await p.keyboard.type("not the password"); await p.keyboard.press("Enter");
ok("a wrong one is refused", await until(p, () => /isn't the password/.test(document.body.innerText)), await text(p, "main"));
await press("Control", "a"); await p.keyboard.type("test-password-123"); await p.keyboard.press("Enter");
ok("the right one opens it", await until(p, () => document.querySelectorAll('[data-ec="turn"]').length > 0), await text(p, "main"));
await click(p, "Chat options", "header"); await click(p, "Remove the lock"); await wait(500);
await p.evaluate(() => 0); await list();
ok("unlocked for good", await until(p, w => [...document.querySelectorAll('[data-ec="chat-row"]')].some(x => x.innerText.includes("Renamed " + w)), word));

// --- many chats at once
for (const n of [1, 2]) { await p.goto(base + "/chat", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(400); await ask(p, "say bulk" + word + n); }
await p.goto(base + "/chat?view=chats", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('main input[name="filter"]')); await wait(600);
await p.focus('main input[name="filter"]'); await p.keyboard.type("bulk" + word); await wait(500);
await axe(p, "all chats"); await fits(p, "all chats"); await shot("manage");
await click(p, "Select all", "main"); ok("two are selected", /2 selected/.test(await text(p, "main")), await text(p, "main"));
await click(p, "Archive", "main"); ok("and archived", await until(p, () => /2 chats archived/.test(document.body.innerText)));

// --- a temporary chat, kept
await p.goto(base + "/chat?temp=1", { waitUntil: "domcontentloaded" }); await until(p, () => /Use what Glimmer knows/.test(document.body.innerText)); await wait(300);
await click(p, "Use what Glimmer knows about me"); await ask(p, "say hidden " + word);
await click(p, "Keep this chat", "header"); await list();
ok("a temporary chat can be kept", await until(p, w => [...document.querySelectorAll('[data-ec="chat-row"]')].some(x => x.innerText.includes(w) && /About/.test(x.innerText)) || document.querySelector("h1").innerText !== "Temporary chat", word));

// --- settings
await p.goto(base + "/chat?view=settings", { waitUntil: "domcontentloaded" }); await until(p, () => /How Glimmer answers/.test(document.body.innerText)); await wait(500);
await axe(p, "settings"); await fits(p, "settings"); await shot("settings");
await p.focus('main input[name="what-glimmer-should-call-you"]'); await press("Control", "a"); await p.keyboard.type("Captain"); await click(p, "Save instructions", "main"); await wait(500);
await p.goto(base + "/chat", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(500);
await ask(p, "echo"); ok("the name reaches the model", /Call them Captain/.test(await text(p, '[data-ec="md"]')));

// --- talking, with a stand-in for the browser's speech
await browserSpeech(p);
await p.evaluateOnNewDocument(() => {
  window.said = []; window.heard = [];
  window.SpeechRecognition = class { start() { window.ear = this; setTimeout(() => { const t = this.onresult && window.heard.shift(); if (t) this.onresult({ results: [[{ transcript: t }]] }); }, 200); } stop() { setTimeout(() => this.onend?.(), 20); } abort() { this.stop(); } };
  const syn = { getVoices: () => [], speak: u => { window.said.push(u.text); setTimeout(() => u.onend?.(), 60); }, cancel: () => {}, addEventListener() {}, removeEventListener() {} };
  Object.defineProperty(window, "speechSynthesis", { get: () => syn });
  window.SpeechSynthesisUtterance = class { constructor(t) { this.text = t; } };
});
await p.goto(base + "/chat", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(400);
await p.evaluate(() => window.heard.push("say One whole sentence. And then another one.", "say Goodbye now."));
await click(p, "Talk"); ok("it listens", await until(p, () => /Listening/.test(document.querySelector('[data-ec="voice"]')?.innerText || ""))); await axe(p, "talking"); await shot("voice");
ok("what I say is sent and the answer read out", await until(p, () => window.said.join(" ").includes("One whole sentence.") && window.said.join(" ").includes("And then another one.")), await p.evaluate(() => window.said));
ok("then it listens again", await until(p, () => window.said.join(" ").includes("Goodbye now.")), await p.evaluate(() => window.said));
await click(p, "End", '[data-ec="voice"]'); ok("until I end it", await until(p, () => !document.querySelector('[data-ec="voice"]')));
await browserSpeech(p, "");
await finish();

// Unsent messages, messages that wait, replies elsewhere, documents as they
// are written, and pasting.
import { ok, open, click, has, text, box, type, send, ask, idle, turns, param, axe, fits, finish, until, wait, browser, phone } from "./lib.mjs";

const p = await open();
// --- drafts
await ask(p, "say hello one");
const a = await param(p, "c");
await type(p, "unsent in A"); await wait(1200);
if (phone) await click(p, "Chats");
await click(p, "New chat"); await until(p, () => !new URLSearchParams(location.search).get("c"));
await wait(400);
ok("a new chat starts empty", await box(p) === "", await box(p));
await type(p, "unsent in new"); await wait(200);
await p.evaluate(() => history.back()); await until(p, c => new URLSearchParams(location.search).get("c") === c, a);
ok("the draft is back in its chat", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "unsent in A"), await box(p));
const p2 = await open("/chat?c=" + a);
ok("and on another device", await until(p2, () => document.querySelector('[data-ec="composer"] textarea').value === "unsent in A"), await box(p2));
await p2.goto(p2.url().split("?")[0], { waitUntil: "domcontentloaded" }); await wait(600);
ok("the new chat's draft was kept too", await until(p2, () => document.querySelector('[data-ec="composer"] textarea')?.value === "unsent in new"), await box(p2));
await type(p2, ""); await wait(1200); await p2.close();

// --- double sending
await p.goto(p.url().split("?")[0], { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="composer"] textarea')); await wait(500);
await type(p, "say only once");
await p.keyboard.press("Enter"); await p.keyboard.press("Enter"); await p.keyboard.press("Enter");
await until(p, () => new URLSearchParams(location.search).get("c")); await idle(p); await wait(500);
ok("Enter three times sends once", JSON.stringify(await turns(p)) === JSON.stringify(["say only once", "only once"]), await turns(p));
ok("the box is empty afterwards", await box(p) === "", await box(p));

// --- the queue
await send(p, "pause 4\nsay slow answer");
await until(p, () => !!document.querySelector('[data-ec="live"]'));
await send(p, "say second"); await send(p, "say third"); await send(p, "say fourth");
ok("three wait", await until(p, () => document.querySelectorAll('[data-ec="waiting"]').length === 3), await text(p, '[data-ec="dock"]'));
await fits(p, "the queue"); await axe(p, "messages waiting");
await p.screenshot({ path: process.env.SHOTS ? `${process.env.SHOTS}/queue-${phone ? "phone" : "wide"}.png` : "/dev/null" }).catch(() => {});
await click(p, "Remove", '[data-ec="waiting"]:nth-child(1), div:nth-child(3) > div > [data-ec="waiting"]');
ok("one is removed", await until(p, () => document.querySelectorAll('[data-ec="waiting"]').length === 2));
await click(p, "Edit", '[data-ec="waiting"]');
await until(p, () => document.activeElement?.name === "waiting");
await p.keyboard.down("Control"); await p.keyboard.press("a"); await p.keyboard.up("Control"); await p.keyboard.type("say edited"); await p.keyboard.press("Enter");
const c = await param(p, "c");
const p3 = await open("/chat?c=" + c);
ok("another page sees the queue", await until(p3, () => document.querySelectorAll('[data-ec="waiting"]').length === 2), await text(p3, '[data-ec="dock"]'));
ok("everything is sent in turn", await until(p, () => /edited$/.test([...document.querySelectorAll('[data-ec="turn"] [data-ec="md"]')].at(-1)?.innerText.trim() || "") && !document.querySelector('[data-ec="live"]')), await turns(p));
ok("on the other page too", await until(p3, () => /edited$/.test([...document.querySelectorAll('[data-ec="turn"] [data-ec="md"]')].at(-1)?.innerText.trim() || "")), await turns(p3));
ok("in order", (await turns(p)).filter((_, i) => i % 2).slice(1).join() === "slow answer,second,edited" || (await turns(p)).filter((_, i) => i % 2).slice(1).join() === "slow answer,third,edited", await turns(p));

await p3.close(); await p.bringToFront();

// --- stop keeps the queue; send now
await send(p, "pause 30\nsay never"); await until(p, () => !!document.querySelector('[data-ec="live"]'));
await send(p, "say after stop"); await until(p, () => document.querySelectorAll('[data-ec="waiting"]').length === 1);
await click(p, "Stop"); await until(p, () => !document.querySelector('[data-ec="live"]')); await wait(600);
ok("a stop keeps the message", /still waiting/.test(await text(p, '[data-ec="dock"]')), await text(p, '[data-ec="dock"]'));
await click(p, "Send now");
ok("until it is sent by hand", await until(p, () => [...document.querySelectorAll('[data-ec="turn"] [data-ec="md"]')].at(-1)?.innerText.trim() === "after stop" && !document.querySelector('[data-ec="waiting"]')), await turns(p));

// --- replies elsewhere
await send(p, "pause 3\nsay from another chat"); await until(p, () => !!document.querySelector('[data-ec="live"]'));
if (phone) await click(p, "Chats");
await click(p, "New chat"); await wait(300);
if (phone) await click(p, "Chats");
ok("a reply that ends elsewhere is announced", await until(p, () => /There's a reply in/.test(document.querySelector('[data-ec="dock"]').innerText)), await text(p, '[data-ec="dock"]'));
ok("and its chat is marked as new", await until(p, () => [...document.querySelectorAll('[data-ec="chat-row"] a')].some(x => /\(new\)/.test(x.textContent))), await text(p, '[data-ec="chats"]'));
if (phone) await click(p, "Close the list");


// --- a document as it is written
const body = Array.from({ length: 60 }, (_, i) => `Paragraph ${i} of the plan.`).join("\\n\\n");
await p.goto(p.url().split("?")[0], { waitUntil: "domcontentloaded" }); await wait(800);
await send(p, `say Writing it.\ncall write_document {"name":"plan","title":"The plan","kind":"markdown","content":"# Plan\\n\\n${body}"}\nsay Done.`);
if (!phone) {
  ok("the panel opens while it is written", await until(p, () => /Paragraph 3 /.test(document.querySelector('[data-ec="drafting"]')?.innerText || "")), await param(p, "a"));
  await p.screenshot({ path: process.env.SHOTS ? `${process.env.SHOTS}/drafting.png` : "/dev/null" }).catch(() => {});
}
ok("the reply says what it is writing", await until(p, () => /Writing “The plan”, \d+ words/.test(document.querySelector('[data-ec="live"]')?.innerText || "")), await text(p, '[data-ec="live"]'));
await idle(p); await wait(700);
if (!phone) ok("then the canvas takes its place", /^[0-9a-f-]{36}$/.test(await param(p, "a")) && /Paragraph 59/.test(await text(p, '[data-ec="doc"] [data-ec="md"]')), await param(p, "a"));
else ok("phones aren't taken away from the chat", !await param(p, "a"), await param(p, "a"));
if (!phone) { // the owner's edit survives a new version
  await click(p, "Edit", '[data-ec="doc"]');
  await until(p, () => !!document.querySelector("[data-rich]")); await wait(200);
  await p.evaluate(() => { const r = document.createRange(); r.setStart(document.querySelector("[data-rich] p").firstChild, 0); const s = getSelection(); s.removeAllRanges(); s.addRange(r); });
  await p.keyboard.type("MINE ");
  await send(p, 'call edit_document {"name":"plan","old_text":"Paragraph 5 of","new_text":"Paragraph five of"}\nsay Changed.'); await idle(p); await wait(800);
  ok("an edit in progress is not replaced", (await p.$eval("[data-rich]", e => e.innerText)).includes("MINE"));
  ok("and says that the canvas changed", /changed elsewhere meanwhile/.test(await text(p, '[data-ec="doc"]')));
  await click(p, "Done", '[data-ec="doc"]'); await wait(900);
  ok("both changes are kept", /3 of 3/.test(await text(p, '[data-ec="doc"]')) && /MINE[\s\S]*Paragraph five/.test(await text(p, '[data-ec="doc"]')), (await text(p, '[data-ec="doc"]')).slice(0, 200));
}

// --- retry in another way
await p.goto(p.url().split("?")[0], { waitUntil: "domcontentloaded" }); await wait(800);
await ask(p, "echo");
await click(p, "Retry"); await click(p, "Shorter"); await wait(500); await idle(p);
ok("a retry says how", /Answer much more briefly/.test(await text(p, '[data-ec="turn"]')) && /2 of 2/.test(await text(p, '[data-ec="turn"]')), (await text(p, '[data-ec="turn"]')).slice(-300));

// --- pasting
const paste = (html, plain, png) => p.evaluate((html, plain, png) => {
  const t = document.querySelector('[data-ec="composer"] textarea'); t.focus();
  const d = new DataTransfer(); if (html) d.setData("text/html", html); if (plain) d.setData("text/plain", plain);
  if (png) d.items.add(new File([Uint8Array.from(atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="), c => c.charCodeAt(0))], "image.png", { type: "image/png" }));
  const e = new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true }); t.dispatchEvent(e); return e.defaultPrevented;
}, html, plain, png);
await paste("<h2>Hi</h2><ul><li>a <b>b</b></li></ul>", "Hi\na b"); await wait(200);
ok("formatted text becomes Markdown", await box(p) === "## Hi\n\n- a **b**", await box(p));
await p.keyboard.down("Control"); await p.keyboard.press("z"); await p.keyboard.up("Control"); await wait(150);
ok("which can be undone", await box(p) === "", await box(p));
ok("text with a picture of itself stays text", await paste("<div><span>x</span></div>", "x", true) === false);
await paste("", "", true); ok("a picture is attached", await until(p, () => !!document.querySelector('[data-ec="composer"] img')));
await click(p, "Remove image.png");
await paste("", "lorem ipsum ".repeat(1200));
ok("long text becomes a file", await until(p, () => /Pasted text/.test(document.querySelector('[data-ec="composer"]').innerText)));
await click(p, "Show in the box"); await wait(300);
ok("and can go back in the box", (await box(p)).length > 14000 && !await has(p, "Show in the box"), (await box(p)).length);
await type(p, ""); await wait(1100);

// --- temporary
await p.goto(p.url().split("?")[0] + "?temp=1", { waitUntil: "domcontentloaded" }); await wait(800);
await ask(p, "say secret"); await wait(300);
ok("a temporary chat keeps its label", /[Tt]emporary/.test(await text(p, "header")), await text(p, "header"));
await finish();

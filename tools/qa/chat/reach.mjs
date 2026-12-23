// A project's page, documents of other chats, and files that go to a
// connector and come back. The connector is tools/qa/fakeconnector.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, phone, base, param } from "./lib.mjs";

const p = await open("/chat?view=projects"), id = Date.now().toString(36), connector = process.env.CONNECTOR || "http://127.0.0.1:8798";
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/reach-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const field = async (label, v) => { const e = (await p.evaluateHandle(l => [...document.querySelectorAll("input, textarea")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim().startsWith(l)).at(-1), label)).asElement(); if (!e) return ok(`a field “${label}”`, false); await e.evaluate(x => { x.focus(); x.select(); }); await e.type(v); };

// --- a project
if (!await p.evaluate(() => !!document.querySelector('main input[name="name"]')?.checkVisibility())) await click(p, "New project", "main");
await field("Name", `Reach ${id}`); await click(p, "Save project", "main"); await sees(/Start a chat in this project/); const pid = await param(p, "p");
await field("Start a chat", `call write_document {"name":"hull-${id}","title":"Hull ${id}","kind":"markdown","content":"# Hull ${id}\\n\\nPaint it red."}`); await p.keyboard.press("Enter");
ok("a chat starts from its page", await until(p, () => !!new URLSearchParams(location.search).get("c")) && await sees(new RegExp(`Hull ${id}`), '[data-ec="turn"]')); const chat = await param(p, "c"); await wait(1500);
await go(`/chat?view=project&p=${pid}`); ok("its canvases are listed", await sees(new RegExp(`Canvases[\\s\\S]*Hull ${id}`), "main"), await text(p, "main")); ok("and its chats", await p.evaluate(c => !!document.querySelector(`main a[href*="c=${c}"]`), chat));
await click(p, "Add a web page"); await field("Address", "https://example.com/"); await wait(200); await click(p, "Add it"); ok("a web page is kept in its files", await sees(/Example Domain \(example\.com\)\.md/, "main"), (await text(p, "main")).slice(-600));
await axe(p, "a project's page"); await fits(p, "a project's page"); await shot("project");
await click(p, "Add a web page"); await field("Address", "http://127.0.0.1:1/x"); await click(p, "Add it"); ok("a private address is refused", await sees(/private network/)); await p.keyboard.press("Escape");

// --- its document, from a chat outside
await go("/chat"); await ask(p, `call find_documents {"query":"hull-${id} red"}\nsay Nothing?`); ok("words are looked for in the text", await sees(/Looked through your documents/));
await ask(p, `call find_documents {"query":"Hull ${id}"}\nsay Found it.`);
await p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"] details:not([open]) > summary')].forEach(x => x.click())); await wait(500);
const doc = (await text(p, '[data-ec="turn"]')).match(/id: ([0-9a-f-]{36})/)?.[1]; ok("it is found from another chat", !!doc, (await text(p, '[data-ec="turn"]')).slice(-500));
await ask(p, `call edit_document {"name":"${doc}","old_text":"red","new_text":"blue"}\nsay Blue it is.`); await wait(800);
ok("and changed there", await sees(/Paint it blue/) || await (async () => { await p.evaluate(n => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(n)).at(-1)?.click(), `Hull ${id}`); return sees(/Paint it blue/); })(), (await text(p)).slice(-500)); await shot("elsewhere"); await axe(p, "a document of another chat");

// --- a connector
await go("/chat?view=settings"); await click(p, "New connector"); await field("Name", `Cargo ${id}`); await field("Server address", connector + "/open"); await click(p, "Connect"); await sees(/Connected\. It offers/); await p.keyboard.press("Escape");
await go("/chat"); await ask(p, `call run_code ${JSON.stringify({ code: 'writeFile("crates.txt", "ten crates")' })}\nsay ok`);
await ask(p, `call mcp_cargo_${id}_stow {"data":"chatfile:crates.txt"}\necho`); ok("a file goes to a connector and one comes back", await sees(/label\.csv/, '[data-ec="turn"]') && await sees(/Stowed 10 bytes/), (await text(p, '[data-ec="turn"]')).slice(-500)); await shot("stow");
await ask(p, `call read_connector {"connector":"Cargo ${id}","uri":"harbour://tides/may"}\necho`); ok("and it is read from", await sees(/High at noon/), (await text(p, '[data-ec="turn"]')).slice(-500));
await finish();

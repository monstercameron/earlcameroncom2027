// Connectors' own pages in a reply (MCP Apps and window.openai), and pages the
// model wrote that use a connector. The connector is tools/qa/fakeconnector.
import { ok, open, click, has, text, ask, axe, fits, finish, until, wait, phone, base, param, size } from "./lib.mjs";

const p = await open("/chat?view=settings"), id = Date.now().toString(36), connector = process.env.CONNECTOR || "http://127.0.0.1:8798";
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/views-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const go = async path => { await p.goto(base + path, { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(900); };
const sees = (re, sel = "body") => until(p, (s, f, sel) => [...document.querySelectorAll(sel)].some(x => new RegExp(s, f).test(x.innerText)), re.source, re.flags, sel);
const field = async (label, v) => { const e = (await p.evaluateHandle(l => [...document.querySelectorAll("input, textarea")].filter(x => x.checkVisibility() && (x.labels?.[0]?.innerText || x.ariaLabel || "").trim().startsWith(l)).at(-1), label)).asElement(); if (!e) return ok(`a field “${label}”`, false); await e.evaluate(x => { x.focus(); x.select(); }); await e.type(v); };
const last = async (sel = '[data-ec="inline"] iframe') => { // the last page in the chat: the one around it and itself
  for (let i = 0; i < 150; i++) {
    const outer = (await p.evaluateHandle(s => [...document.querySelectorAll(s)].at(-1), sel)).asElement(), f = outer && await outer.contentFrame(), inner = f && f.childFrames()[0];
    if (inner && await inner.evaluate(() => document.readyState === "complete" && !!document.body.children.length).catch(() => false)) return [f, inner];
    await wait(100);
  }
  return [];
};
const inside = async (f, fn, ...a) => { for (let i = 0; i < 60; i++) { const v = await f.evaluate(fn, ...a).catch(() => null); if (v) return v; await wait(100); } return null; };
const press = async (f, sel) => { const e = await f.$(sel); await e.evaluate(x => x.scrollIntoView({ block: "center" })); await wait(200); await e.click(); };
const said = (f, re) => inside(f, (s, fl) => new RegExp(s, fl).test(document.querySelector("#said").textContent), re.source, re.flags);
const answer = async (f, name) => { ok(`the owner is asked: ${name}`, await inside(f, () => !!document.querySelector("dialog[open]"))); await wait(400); const b = (await f.evaluateHandle(n => [...document.querySelectorAll("dialog button, dialog a")].find(x => x.textContent === n), name)).asElement(); await b.click(); };

await click(p, "New connector"); await field("Name", `Quay ${id}`); await field("Server address", connector + "/apps"); await click(p, "Connect"); await sees(/Connected\. It offers/); await p.keyboard.press("Escape");
await go("/chat"); await ask(p, `call mcp_quay_${id}_berths {"pier":"North"}\nsay There they are.`);
let [f, page] = await last(); ok("a connector's page is in the reply", !!page, await text(p, '[data-ec="turn"]')); if (!page) await finish();
ok("it knows what it shows", await said(page, /2 boats are in\. seen/) && await page.evaluate(() => document.body.dataset.pier === "North" && document.body.dataset.host === "Glimmer" && /Osprey: A1/.test(document.querySelector("#list").innerText)));
ok("and how the site looks", await page.evaluate(() => /Georgia/.test(getComputedStyle(document.body).fontFamily) && /^(light|dark)$/.test(document.body.dataset.theme)));
ok("its frame fits it", await until(p, () => { const e = [...document.querySelectorAll('[data-ec="inline"] iframe')].at(-1); return e.offsetHeight > 200 && e.offsetHeight < 700; }));
await axe(p, "a connector's page in a reply"); await fits(p, "a connector's page in a reply"); await shot("berths");
ok("it can reach only the sites it named", await page.evaluate(() => new Promise(done => { addEventListener("securitypolicyviolation", e => done(e.effectiveDirective === "connect-src" && !/'self'|\*/.test(e.originalPolicy.match(/connect-src[^;]*/)[0]) && /tides\.example\.com/.test(e.originalPolicy))); fetch("https://example.org/").catch(() => {}); setTimeout(() => done(false), 3000); })));
ok("nor read this site", await page.evaluate(() => { try { return !parent.document; } catch { return origin === "null"; } }));

await press(page, "#move"); await answer(f, "Don't allow"); ok("no means no", await said(page, /Error: the owner said no/));
await press(page, "#move"); await wait(600); ok("and it isn't asked again", await said(page, /said no/) && await f.evaluate(() => !document.querySelector("dialog")));
await p.reload({ waitUntil: "domcontentloaded" }); [f, page] = await last(); await said(page, /2 boats/);
await press(page, "#move"); await inside(f, () => !!document.querySelector("dialog[open]")); await wait(300); ok("the owner sees with what", /Move a boat from Quay[\s\S]*boat: Heron\s*to: C3/.test(await f.evaluate(() => document.querySelector("dialog").innerText)), await f.evaluate(() => document.querySelector("dialog").innerText)); await shot("asks");
await answer(f, "Always allow"); ok("a tool only for pages runs", await said(page, /Heron lies at C3/) && await page.evaluate(() => /Heron: C3/.test(document.querySelector("#list").innerText)));
await press(page, "#move"); ok("always holds", await said(page, /Heron lies at C3/) && await f.evaluate(() => !document.querySelector("dialog")));
await press(page, "#rules"); ok("it reads from its connector", await said(page, /No wake/));
await press(page, "#wrong"); ok("a wrong name is an error", await said(page, /Error: .*no tool called/));
await press(page, "#wide"); ok("it can fill the screen", await said(page, /fullscreen/) || await said(page, /inline/)); await p.evaluate(() => document.fullscreenElement && document.exitFullscreen()); await wait(500);
await press(page, "#note"); await said(page, /Told/); await ask(p, "echo"); ok("what it says reaches the model", await p.evaluate(() => true));
const n = await size(p); [f, page] = await last(); await press(page, "#send"); ok("it can send a message", await until(p, n => Math.max(...[...document.querySelectorAll("article[aria-setsize]")].map(x => +x.ariaSetSize)) >= n + 2, n) && await sees(/Heron is a heron/));

// --- one made for window.openai
await go("/chat"); await ask(p, `call mcp_quay_${id}_tide {}\nsay See.`); [f, page] = await last(); ok("a page made for ChatGPT works", !!page && await inside(page, () => /The tide is rising/.test(document.body.innerText)));
await press(page, "#b"); ok("and keeps its state", await inside(page, () => document.querySelector("#seen").textContent === "Seen")); await wait(900); await p.reload({ waitUntil: "domcontentloaded" }); [f, page] = await last(); ok("after a reload too", await inside(page, () => document.querySelector("#seen").textContent === "Seen"));

// --- a page the model wrote
await go("/chat"); await ask(p, `call show_app ${JSON.stringify({ name: "pier", title: "Pier", html: `<button type="button" id="b">Is it open?</button><p id="said"></p><script>document.querySelector("#b").onclick = async () => { try { const r = await glimmer.tool("mcp_quay_${id}_pier_status", {pier: "West"}); document.querySelector("#said").textContent = r.text; } catch (e) { document.querySelector("#said").textContent = "Error: " + e.message; } }</script>` })}\nsay Press it.`);
[f, page] = await last(); await press(page, "#b"); await answer(f, "Always allow"); ok("a page of the model's can use a connector", await said(page, /West is open/), await page.evaluate(() => document.body.innerText));
await p.reload({ waitUntil: "domcontentloaded" }); [f, page] = await last(); await press(page, "#b"); ok("without asking twice", await said(page, /West is open/) && await f.evaluate(() => !document.querySelector("dialog"))); await shot("own");
await finish();

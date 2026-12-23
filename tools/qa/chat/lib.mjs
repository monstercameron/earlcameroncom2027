// Helpers for the chat page's browser tests. BASE is a server whose model is
// tools/qa/fakeglimmer; COOKIE is a file with the editor's session.
import puppeteer from "puppeteer-core";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

export const base = process.env.BASE || "http://localhost:3100";
const cookie = readFileSync(process.env.COOKIE || "cookie.txt", "utf8").trim();
export const [w, h] = [+(process.argv[2] || 1440), +(process.argv[3] || 900)];
export const phone = w < 700;
export const browser = await puppeteer.launch({ executablePath: process.env.CHROME || "/usr/bin/google-chrome-stable",
  args: ["--no-sandbox", "--ignore-certificate-errors", "--disable-features=BackForwardCache", "--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream", "--autoplay-policy=no-user-gesture-required"], protocolTimeout: 30000 });
export const wait = ms => new Promise(r => setTimeout(r, ms));

let bad = 0;
export const ok = (name, pass, got) => { if (!pass) bad++; console.log(pass ? "ok  " : "FAIL", name, pass ? "" : got === undefined ? "" : JSON.stringify(got)?.slice(0, 400)); return pass; };
export const finish = async () => { await browser.close(); console.log(bad ? `${bad} FAILED` : "ALL OK"); process.exit(bad ? 1 : 0); };
process.on("unhandledRejection", async e => { console.log("CRASH", String(e?.stack || e).slice(0, 500)); await browser.close(); process.exit(2); });

const quiet = /ERR_INCOMPLETE_CHUNKED|ERR_INTERNET_DISCONNECTED|Ignoring duplicate Content-Security|status of 42[23]|https:\/\/example\.org\/|ERR_ABORTED|net::ERR_NETWORK_CHANGED|favicon/;
export const open = async (path = "/chat", { width = w, height = h, ctx = browser, before } = {}) => {
  const p = await ctx.newPage();
  if (before) await p.evaluateOnNewDocument(before);
  await p.setCookie({ name: "ec_admin", value: cookie, url: base });
  p.on("console", m => { if (process.env.LOG) console.log("    log", m.text().slice(0, 3000)); if (m.type() === "error" && !quiet.test(m.text())) ok("no console errors", false, m.text().slice(0, 300)); });
  p.on("pageerror", e => /nope|nothing is not defined|^data-value=/.test(e.message) || ok("no page errors", false, e.message));
  if (process.env.NET) {
    p.on("response", async r => { if (r.status() >= 400) console.log("    ", r.status(), r.url(), (await r.text().catch(() => "")).slice(0, 200)); });
    p.on("requestfailed", r => console.log("     failed", r.failure()?.errorText, r.url(), r.postData()?.slice(0, 200)));
  }
  await p.setViewport({ width, height, hasTouch: false });
  await p.goto(base + path, { waitUntil: "domcontentloaded" });
  await until(p, () => !!document.querySelector('[data-ec="chat"]'));
  await wait(500);
  return p;
};
export const until = async (p, f, ...a) => {
  for (let i = 0; i < 100; i++) { if (await p.evaluate(f, ...a).catch(() => false)) return true; await wait(100); }
  console.log("     timed out:", String(f).slice(0, 160), JSON.stringify(a)); return false;
};
// find a control by its name, the last visible one unless n is given
export const find = async (p, name, scope = "body") => {
  const e = await p.evaluateHandle((name, scope) => [...document.querySelectorAll(scope)].flatMap(r => [...r.querySelectorAll('button, a, summary, label, [role^="menuitem"], [role="option"], [role="tab"], [role="switch"], [role="checkbox"], [role="radio"]')])
    .filter(x => x.checkVisibility({ visibilityProperty: true }) && (x.getAttribute("aria-label") || x.innerText || "").trim().replace(/\s+/g, " ").replace(/ [^\w\s]$/, "") === name).at(-1), name, scope);
  return e.asElement();
};
export const click = async (p, name, scope) => {
  let e; for (let i = 0; i < 40 && !(e = await find(p, name, scope)); i++) await wait(100);
  if (!e) return ok(`there is a “${name}”`, false);
  await e.evaluate(x => { x.scrollIntoView({ block: "nearest" }); x.click(); }); await wait(250); return true;
};
export const has = async (p, name, scope) => !!await find(p, name, scope);
// browserSpeech has the browser speak and listen, or with "" Glimmer again.
export const browserSpeech = async (p, who = "browser") => {
  await p.goto(base + "/chat?view=settings", { waitUntil: "domcontentloaded" }); await until(p, () => !!document.querySelector('[data-ec="chat"]')); await wait(1200);
  for (const l of ["Who speaks", "Who listens"]) {
    const e = await p.evaluateHandle(l => [...document.querySelectorAll('[data-ec="own-voice"] select')].find(x => (x.labels?.[0]?.innerText || x.ariaLabel || "").trim() === l), l);
    if (e.asElement()) { await e.asElement().select(who); await wait(600); }
  }
};
export const text = (p, sel = "body") => p.evaluate(s => [...document.querySelectorAll(s)].map(x => x.innerText).join("\n"), sel);
export const box = p => p.evaluate(() => document.querySelector('[data-ec="composer"] textarea')?.value);
export const type = async (p, s) => { // into the message box, as one insertion
  await p.focus('[data-ec="composer"] textarea');
  await p.evaluate(s => { const t = document.querySelector('[data-ec="composer"] textarea'); t.select(); document.execCommand("insertText", false, s); }, s); await wait(120);
};
export const send = async (p, s) => { await type(p, s); await click(p, await has(p, "Send") ? "Send" : "Send next", '[data-ec="composer"]'); };
export const idle = p => until(p, () => !document.querySelector('[data-ec="live"]') && document.querySelectorAll('[data-ec="turn"]').length > 0);
export const turns = p => p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"]')].map(x => (x.querySelector("p, [data-ec=md]")?.innerText || "").trim()));
export const size = p => p.evaluate(() => Math.max(0, ...[...document.querySelectorAll('article[aria-setsize]')].map(x => +x.ariaSetSize))); // messages in the chat
export const ask = async (p, s) => { const n = await size(p); await send(p, s); await until(p, n => Math.max(0, ...[...document.querySelectorAll('article[aria-setsize]')].map(x => +x.ariaSetSize)) >= n + 2 && !document.querySelector('[data-ec="live"]'), n); await wait(200); };
export const param = (p, k) => p.evaluate(k => new URLSearchParams(location.search).get(k), k);
export const axe = async (p, name) => {
  await p.evaluate(readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8") + ";0");
  const v = await p.evaluate(async () => (await axe.run(document, { runOnly: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"] })).violations.map(v => v.id + ": " + v.nodes.slice(0, 2).map(n => n.target + " " + n.failureSummary?.split("\n")[1]).join(" / ")));
  ok("accessible: " + name, v.length === 0, v);
};
export const fits = async (p, name) => { const o = await p.evaluate(() => document.documentElement.scrollWidth - innerWidth); ok("no sideways scroll: " + name, o <= 0, o); };

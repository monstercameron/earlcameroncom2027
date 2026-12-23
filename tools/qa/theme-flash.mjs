// node theme-flash.mjs <url> <system light|dark> [choose-light]: records data-theme and
// the backgrounds on every frame from first paint to fw:ready + 1 s, on a slow
// network. Exactly one state may appear (dark, or light after choose-light).
// Exits 1 if the theme or background ever changes, or the canvas behind the shell
// isn't the shell's colour.
import { spawn } from "node:child_process"; import { mkdtempSync, readFileSync } from "node:fs"; import { tmpdir } from "node:os"; import { join } from "node:path";
const [url, scheme, cookie] = process.argv.slice(2), dir = mkdtempSync(join(tmpdir(), "fl-")), sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn("google-chrome-stable", ["--headless=new", "--no-first-run", "--ignore-certificate-errors", `--user-data-dir=${dir}`, "--remote-debugging-port=0", "about:blank"], { stdio: "ignore" });
let t; for (let i = 0; i < 150 && !t; i++) { await sleep(200); try { const port = readFileSync(join(dir, "DevToolsActivePort"), "utf8").split("\n")[0]; t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page"); } catch {} }
if (!t) { console.log("Chrome did not start"); chrome.kill(); process.exit(1); }
const ws = new WebSocket(t.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r);
let id = 0; const p = new Map(); ws.onmessage = e => { const m = JSON.parse(e.data); if (p.has(m.id)) { p.get(m.id)(m); p.delete(m.id); } };
const send = (method, params = {}) => new Promise(r => { const i = ++id; p.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async x => (await send("Runtime.evaluate", { expression: x, returnByValue: true, awaitPromise: true })).result.result?.value;
await send("Page.enable"); await send("Network.enable");
await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: scheme }] });
await send("Network.emulateNetworkConditions", { offline: false, latency: 150, downloadThroughput: 1.6e6 / 8 * 4, uploadThroughput: 750e3 / 8 });
if (cookie === "choose-light") { // the real flow: pick light with the toggle, then come back
  await send("Page.navigate", { url }); for (let i = 0; i < 60; i++) { await sleep(500); if (await ev("!!document.querySelector('[data-testid=mode-toggle]') && !!window.__fwReadyOnce")) break; }
  await sleep(500); console.log("  toggle click ->", await ev(`(()=>{document.querySelector('[data-testid=mode-toggle]').click(); return new Promise(r=>setTimeout(()=>r(document.querySelector('[data-theme]').dataset.theme+" cookie="+document.cookie+" storage="+localStorage.getItem("gwfw.mode")),300))})()`)); }
await send("Page.addScriptToEvaluateOnNewDocument", { source: `window.__log=[]; let last="";
 const snap=w=>{if(!document.documentElement||!document.body)return; const d=document.querySelector("[data-theme]"); const s=(d?d.dataset.theme:"none")+" html:"+getComputedStyle(document.documentElement).backgroundColor+" shell:"+(d?getComputedStyle(d).backgroundColor:"-"); if(s!==last){__log.push(Math.round(performance.now())+"ms "+w+" "+s); last=s}};
 (function f(){snap("frame"); if(!window.__ready) requestAnimationFrame(f)})();
 addEventListener("fw:ready",()=>{window.__ready=1; window.__fwReadyOnce=1; snap("ready"); setTimeout(()=>snap("ready+1s"),1000)});` });
await send("Page.navigate", { url });
for (let i = 0; i < 60; i++) { await sleep(500); if (await ev("!!window.__ready")) break; }
await sleep(1500);
console.log(`${url} system=${scheme} ${cookie||"no cookie"}:\n  ` + (await ev("__log.join('\\n  ')")));
const states = await ev("__log.length");
const same = await ev(`__log.every(l => { const [, h, s] = l.match(/html:(.*) shell:(.*)/); return h === s; })`);
if (!same) console.log("  FAIL: the page behind the shell has another colour, so it can flash");
chrome.kill(); process.exit(states === 1 && same ? 0 : 1);

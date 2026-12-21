// node keyboard.mjs <url> <width>: the first 22 tab stops each have a visible focus
// ring and a size; the menu (phones) or Services popover opens with Enter and
// closes with Escape, focus returning to its button. Exits 1 on any failure.
import { spawn } from "node:child_process"; import { mkdtempSync } from "node:fs"; import { tmpdir } from "node:os"; import { join } from "node:path";
const [url, width] = process.argv.slice(2), port = 9365, sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn("google-chrome-stable", ["--headless=new", "--no-first-run", "--ignore-certificate-errors", `--user-data-dir=${mkdtempSync(join(tmpdir(), "kb-"))}`, `--remote-debugging-port=${port}`, "about:blank"], { stdio: "ignore" });
let t; for (let i = 0; i < 50 && !t; i++) { await sleep(200); try { t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page"); } catch {} }
const ws = new WebSocket(t.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r);
let id = 0; const p = new Map(); ws.onmessage = e => { const m = JSON.parse(e.data); if (p.has(m.id)) { p.get(m.id)(m); p.delete(m.id); } };
const send = (method, params = {}) => new Promise(r => { const i = ++id; p.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async x => (await send("Runtime.evaluate", { expression: x, returnByValue: true, awaitPromise: true })).result.result?.value;
const key = async (k, code, kc) => { await send("Input.dispatchKeyEvent", { type: "keyDown", key: k, code, windowsVirtualKeyCode: kc, ...(k === "Enter" ? { text: "\r" } : {}) }); await send("Input.dispatchKeyEvent", { type: "keyUp", key: k, code, windowsVirtualKeyCode: kc }); await sleep(120); };
await send("Page.enable"); await send("Emulation.setDeviceMetricsOverride", { width: +width, height: 860, deviceScaleFactor: 1, mobile: +width < 600 });
await send("Page.addScriptToEvaluateOnNewDocument", { source: `addEventListener("fw:ready",()=>{window.__ready=1})` });
await send("Page.navigate", { url }); for (let i = 0; i < 30; i++) { await sleep(300); if (await ev("!!window.__ready")) break; } await sleep(800);
const focused = `(()=>{const e=document.activeElement; if(!e||e===document.body) return "body"; const cs=getComputedStyle(e); const ring=(cs.outlineStyle!=="none"&&parseFloat(cs.outlineWidth)>0)||/rgb/.test(cs.boxShadow); const r=e.getBoundingClientRect(); const name=(e.getAttribute("aria-label")||e.textContent||"").trim().replace(/\\s+/g," ").slice(0,38); return (ring?"ring ":"NO-RING ")+(r.width&&r.height?"":"INVISIBLE ")+e.tagName.toLowerCase()+" '"+name+"'"+(e.getAttribute("aria-expanded")?" expanded="+e.getAttribute("aria-expanded"):"")})()`;
console.log(`== ${url} @${width}: first 22 tab stops`);
const seen = [];
for (let i = 0; i < 22; i++) { await key("Tab", "Tab", 9); seen.push(await ev(focused)); }
seen.forEach((s, i) => console.log(String(i + 1).padStart(3), s));
const sel = +width < 600 ? "[aria-controls$='-links']" : "[aria-haspopup=dialog]";
const r1 = await ev(`(()=>{const b=document.querySelector("${sel}"); if(!b) return "no trigger"; b.focus(); return "focused: "+b.textContent.trim().slice(0,20)})()`);
await key("Enter", "Enter", 13); await sleep(300);
const open = await ev(`(()=>{const b=document.querySelector("${sel}"); const panel=document.getElementById(b.getAttribute("aria-controls")); const vis=panel&&panel.getBoundingClientRect().height>0&&getComputedStyle(panel).visibility!=="hidden"; return "expanded="+b.getAttribute("aria-expanded")+" panelVisible="+vis+" focusIn="+(panel?.contains(document.activeElement))+" active="+document.activeElement.tagName+":"+(document.activeElement.textContent||"").trim().slice(0,20)})()`);
await key("Escape", "Escape", 27); await sleep(300);
const closed = await ev(`(()=>{const b=document.querySelector("${sel}"); return "expanded="+b.getAttribute("aria-expanded")+" focusBack="+(document.activeElement===b)})()`);
console.log(`== ${sel}: ${r1} | Enter -> ${open} | Escape -> ${closed}`);
const failed = seen.some(s => /NO-RING|INVISIBLE/.test(s)) || !/expanded=true panelVisible=true/.test(open) || !/expanded=false focusBack=true/.test(closed);
console.log(failed ? "FAIL" : "ok");
chrome.kill(); process.exit(failed ? 1 : 0);

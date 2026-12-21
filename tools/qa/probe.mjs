// node probe.mjs <url> <width> <js-expression> [script-to-inject-first]: evaluate an
// expression in the loaded page and print the result (e.g. inject
// node_modules/axe-core/axe.min.js and call axe.run).
import { spawn } from "node:child_process"; import { mkdtempSync } from "node:fs"; import { tmpdir } from "node:os"; import { join } from "node:path";
const [url, width, expr] = process.argv.slice(2), port = 9363, sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn("google-chrome-stable", ["--headless=new", "--no-first-run", "--ignore-certificate-errors", `--user-data-dir=${mkdtempSync(join(tmpdir(), "pr-"))}`, `--remote-debugging-port=${port}`, "about:blank"], { stdio: "ignore" });
let t; for (let i = 0; i < 50 && !t; i++) { await sleep(200); try { t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page"); } catch {} }
const ws = new WebSocket(t.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r);
let id = 0; const p = new Map(); ws.onmessage = e => { const m = JSON.parse(e.data); if (p.has(m.id)) { p.get(m.id)(m); p.delete(m.id); } };
const send = (method, params = {}) => new Promise(r => { const i = ++id; p.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
await send("Page.enable"); await send("Emulation.setDeviceMetricsOverride", { width: +width, height: 800, deviceScaleFactor: 1, mobile: true });
await send("Page.navigate", { url }); await sleep(4000);
if (process.argv[5]) await send("Runtime.evaluate", { expression: (await import("node:fs")).readFileSync(process.argv[5], "utf8") });
const r = (await send("Runtime.evaluate", { expression: expr, returnByValue: true, awaitPromise: true })).result;
console.log(JSON.stringify(r.result?.value ?? r, null, 1)); chrome.kill(); process.exit(0);

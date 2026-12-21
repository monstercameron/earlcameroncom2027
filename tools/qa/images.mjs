// node images.mjs <width> <url>...: which images download before any scrolling,
// and whether each is in view, below or hidden (lazy, decoding, fetchpriority).
import { spawn } from "node:child_process"; import { mkdtempSync } from "node:fs"; import { tmpdir } from "node:os"; import { join } from "node:path";
const port = 9353, sleep = ms => new Promise(r => setTimeout(r, ms)), width = +process.argv[2];
const chrome = spawn("google-chrome-stable", ["--headless=new", "--no-first-run", "--ignore-certificate-errors", `--user-data-dir=${mkdtempSync(join(tmpdir(), "im-"))}`, `--remote-debugging-port=${port}`, "about:blank"], { stdio: "ignore" });
let t; for (let i = 0; i < 50 && !t; i++) { await sleep(200); try { t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page"); } catch {} }
const ws = new WebSocket(t.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r);
let id = 0; const p = new Map(); let reqs = [];
ws.onmessage = e => { const m = JSON.parse(e.data); if (p.has(m.id)) { p.get(m.id)(m); p.delete(m.id); }
  if (m.method === "Network.responseReceived" && m.params.type === "Image") reqs.push(new URL(m.params.response.url).pathname + " " + Math.round(m.params.response.encodedDataLength/1024) + "KB"); };
const send = (method, params = {}) => new Promise(r => { const i = ++id; p.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async x => (await send("Runtime.evaluate", { expression: x, returnByValue: true, awaitPromise: true })).result.result?.value;
await send("Page.enable"); await send("Network.enable"); await send("Network.setCacheDisabled", { cacheDisabled: true });
await send("Emulation.setDeviceMetricsOverride", { width, height: width < 600 ? 844 : 900, deviceScaleFactor: 1, mobile: width < 600 });
for (const url of process.argv.slice(3)) {
  reqs = [];
  await send("Page.navigate", { url }); await sleep(5000);
  const imgs = await ev(`[...document.images].map(i => { const r = i.getBoundingClientRect(); return [i.currentSrc && new URL(i.currentSrc).pathname, i.loading, i.decoding, i.getAttribute("fetchpriority"), r.width > 0 && r.top < innerHeight ? "in-view" : (r.width ? "below" : "hidden"), i.complete && i.naturalWidth > 0] })`);
  console.log(`\n${url} @${width}: ${reqs.length} image downloads before scrolling`); for (const r of reqs) console.log("  got", r);
  for (const i of imgs) console.log("  img", JSON.stringify(i));
}
chrome.kill(); process.exit(0);

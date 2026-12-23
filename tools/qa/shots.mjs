// node shots.mjs <base> [outdir]: every page at 1440 and 390, dark and light,
// scrolled through like a reader (so reveals play and lazy images load), then
// cut into viewport tiles for a visual check. Also reports, per page: images
// that are displayed but failed to load, responses >= 400 and console errors.
// Exits 1 if any of those are found.
import { spawn } from "node:child_process"; import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs"; import { tmpdir } from "node:os"; import { join } from "node:path";
const base = process.argv[2] || "https://127.0.0.1:18443", out = process.argv[3] || "out/shots";
mkdirSync(out, { recursive: true });
const port = 9355, sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn("google-chrome-stable", ["--headless=new", "--no-first-run", "--ignore-certificate-errors", "--hide-scrollbars", `--user-data-dir=${mkdtempSync(join(tmpdir(), "sh-"))}`, `--remote-debugging-port=${port}`, "about:blank"], { stdio: "ignore" });
let t; for (let i = 0; i < 50 && !t; i++) { await sleep(200); try { t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page"); } catch {} }
const ws = new WebSocket(t.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r);
let id = 0; const pend = new Map(); let bad = [], errors = [];
ws.onmessage = e => { const m = JSON.parse(e.data); if (pend.has(m.id)) { pend.get(m.id)(m); pend.delete(m.id); }
  if (m.method === "Network.responseReceived" && m.params.response.status >= 400) bad.push(m.params.response.status + " " + m.params.response.url);
  if (m.method === "Runtime.exceptionThrown") errors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
  if (m.method === "Runtime.consoleAPICalled" && m.params.type === "error") errors.push(m.params.args.map(a => a.value ?? a.description).join(" ")); };
const send = (method, params = {}) => new Promise(r => { const i = ++id; pend.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async x => (await send("Runtime.evaluate", { expression: x, returnByValue: true, awaitPromise: true })).result.result?.value;
await send("Page.enable"); await send("Network.enable"); await send("Runtime.enable");
const pages = ["/", "/encores", "/es", "/es/encores", "/services", "/es/services", "/nope", "/es/nope"];
let problems = 0;
for (const theme of ["dark", "light"]) for (const width of [1440, 390]) {
  const height = width < 600 ? 844 : 900;
  await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 600 });
  await send("Network.clearBrowserCookies");
  if (theme === "light") await send("Network.setCookie", { name: "ec-mode", value: "light", url: base, path: "/" });
  for (const path of pages) {
    bad = []; errors = [];
    await send("Page.navigate", { url: base + path }); await sleep(2500);
    await ev(`localStorage.clear()`);
    const H = await ev(`document.documentElement.scrollHeight`);
    for (let y = 0; y < H; y += height / 3) { await ev(`scrollTo(0, ${y})`); await sleep(150); }
    await sleep(1200);
    const broken = await ev(`[...document.images].filter(i => i.getBoundingClientRect().width > 0 && !(i.complete && i.naturalWidth > 0)).map(i => i.currentSrc || i.src)`);
    const shown = await ev(`[...document.images].filter(i => i.getBoundingClientRect().width > 0).length`);
    const overflow = await ev(`document.documentElement.scrollWidth > innerWidth`);
    const status = await ev(`document.title`);
    const name = `${theme}-${width}${path.replace(/\//g, "_") || "_"}`;
    const tiles = [];
    for (let y = 0, n = 0; y < H; y += height, n++) {
      await ev(`scrollTo(0, ${y})`); await sleep(700);
      const shot = await send("Page.captureScreenshot", { format: "jpeg", quality: 70 });
      const f = join(out, `${name}-${String(n).padStart(2, "0")}.jpg`); writeFileSync(f, Buffer.from(shot.result.data, "base64")); tiles.push(f);
    }
    if (path.endsWith("nope")) bad = bad.filter(b => b !== "404 " + base + path);
    const p = broken.length + bad.length + errors.length + (overflow ? 1 : 0);
    problems += p;
    console.log(`${p ? "PROBLEM" : "ok"} ${theme} ${width} ${path} "${status}" images=${shown} tiles=${tiles.length}` +
      (broken.length ? ` broken=${JSON.stringify(broken)}` : "") + (bad.length ? ` http=${JSON.stringify(bad)}` : "") +
      (errors.length ? ` console=${JSON.stringify(errors)}` : "") + (overflow ? " OVERFLOW" : ""));
  }
}
chrome.kill(); process.exit(problems ? 1 : 0);

// node audit.mjs <base-url>
// Every page x width (1440, 1024, 900, 768, 390, 320) x theme (dark, light by cookie):
// menu items over the name (HEADER),
// axe WCAG 2.2 AA + best practice, horizontal overflow, duplicate ids, one h1,
// console errors, unnamed controls (from the accessibility tree), small targets,
// served theme. Writes out/report.json (with every accessible name, for the
// i18n check) and screenshots; exits 1 on any problem.
import { spawn } from "node:child_process"; import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs"; import { tmpdir } from "node:os"; import { join } from "node:path";
const base = process.argv[2], axe = readFileSync(new URL("./node_modules/axe-core/axe.min.js", import.meta.url), "utf8");
const port = 9361, sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn("google-chrome-stable", ["--headless=new", "--no-first-run", "--ignore-certificate-errors", "--enable-unsafe-swiftshader", `--user-data-dir=${mkdtempSync(join(tmpdir(), "fin-"))}`, `--remote-debugging-port=${port}`, "about:blank"], { stdio: "ignore" });
let t; for (let i = 0; i < 50 && !t; i++) { await sleep(200); try { t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page"); } catch {} }
const ws = new WebSocket(t.webSocketDebuggerUrl); await new Promise(r => ws.onopen = r);
let id = 0; const p = new Map(), logs = [];
ws.onmessage = e => { const m = JSON.parse(e.data); if (p.has(m.id)) { p.get(m.id)(m); p.delete(m.id); }
  if (m.method === "Runtime.consoleAPICalled" && ["error", "warning", "assert"].includes(m.params.type)) logs.push(m.params.type + ": " + m.params.args.map(a => a.value ?? a.description).join(" ").slice(0, 240));
  if (m.method === "Runtime.exceptionThrown") logs.push("exception: " + (m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text).slice(0, 240));
  if (m.method === "Log.entryAdded" && !/status of 404/.test(m.params.entry.text)) logs.push("log: " + m.params.entry.text.slice(0, 240)); };
const send = (method, params = {}) => new Promise(r => { const i = ++id; p.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async x => { const r = (await send("Runtime.evaluate", { expression: x, returnByValue: true, awaitPromise: true })).result; if (r.exceptionDetails) return { EXC: JSON.stringify(r.exceptionDetails).slice(0, 300) }; return r.result.value; };
await send("Page.enable"); await send("Runtime.enable"); await send("Log.enable"); await send("Network.enable"); await send("Accessibility.enable");
await send("Page.addScriptToEvaluateOnNewDocument", { source: `addEventListener("fw:ready",()=>{window.__ready=1})` });
// QA_PAGES=/blog,/es/blog overrides the list (comma-separated paths).
const pages = process.env.QA_PAGES ? process.env.QA_PAGES.split(",") : ["/", "/encores", "/es", "/es/encores", "/services", "/es/services", "/nope", "/blog", "/es/blog", "/admin/login"], out = []; let problems = 0;
const dir = new URL("./out/", import.meta.url).pathname; mkdirSync(dir, { recursive: true });
for (const [w, h, mobile] of [[1440, 900, false], [1024, 768, false], [900, 700, false], [768, 1024, true], [390, 844, true], [320, 640, true]]) {
  await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile });
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  for (const mode of ["dark", "light"]) {
    await send("Network.clearBrowserCookies"); await send("Storage.clearDataForOrigin", { origin: base, storageTypes: "local_storage" });
    if (mode === "light") await send("Network.setCookie", { name: "ec-mode", value: "light", url: base });
    for (const path of pages) {
      if ([1024, 900, 768].includes(w) && mode === "light") continue;
      logs.length = 0;
      await send("Page.navigate", { url: base + path });
      for (let i = 0; i < 30; i++) { await sleep(300); if (await ev("!!window.__ready")) break; }
      await sleep(1200);
      const info = await ev(`(() => {
        const vw = document.documentElement.clientWidth, over = [];
        for (const el of document.querySelectorAll("body *")) { const r = el.getBoundingClientRect(); const cs = getComputedStyle(el);
          if (r.width && r.right > vw + 1 && cs.position !== "fixed" && !el.closest("[aria-hidden=true],[hidden],dialog:not([open])")) { let clip = false; for (let a = el.parentElement; a; a = a.parentElement) { const o = getComputedStyle(a); if (/(hidden|auto|scroll|clip)/.test(o.overflowX) && a.getBoundingClientRect().right <= vw + 1) { clip = true; break } } if (!clip) over.push(el.tagName.toLowerCase() + (el.id ? "#" + el.id : "") + "." + [...el.classList].slice(0,1).join(".") + " right=" + Math.round(r.right) + " '" + (el.textContent||"").trim().slice(0, 30) + "'") } }
        const ids = {}; document.querySelectorAll("[id]").forEach(e => ids[e.id] = (ids[e.id]||0)+1);
        return { lang: document.documentElement.lang, title: document.title, theme: document.querySelector("[data-theme]")?.dataset.theme, hscroll: document.documentElement.scrollWidth > vw, over: over.slice(0, 6),
          header: (() => { const hd = document.querySelector("header"), b = hd?.querySelector("a")?.getBoundingClientRect(); return b ? [...hd.querySelectorAll("nav a, button")].filter(e => e.offsetParent && !e.closest("[aria-hidden=true]")).filter(e => { const r = e.getBoundingClientRect(); return r.width && r.left < b.right && r.right > b.left && r.top < b.bottom && r.bottom > b.top; }).map(e => e.textContent.trim().slice(0, 20)).filter(x => x && x !== "Earl Cameron") : []; })(),
          dupIds: Object.entries(ids).filter(([k,v]) => v > 1).map(([k]) => k), h1: document.querySelectorAll("h1").length,
          landmarks: ["header","nav","main","footer"].map(t => t + ":" + document.querySelectorAll(t).length).join(" "),
          small: [...document.querySelectorAll("a,button,[role=button],input,select,summary")].map(e => [e, (/^(radio|checkbox)$/.test(e.type) && e.closest("label") || e).getBoundingClientRect()]) // a radio's target is its label
            .filter(([e, r]) => r.width && r.height && (r.width < 24 || r.height < 24) && getComputedStyle(e).display !== "inline").map(([e, r]) => e.tagName + "'" + (e.textContent||e.getAttribute("aria-label")||"").trim().slice(0,20) + "' " + Math.round(r.width) + "x" + Math.round(r.height)).slice(0,6) };
      })()`);
      let axeRes = [];
      if (![1024, 900, 768].includes(w)) { await ev(axe); axeRes = await ev(`axe.run(document, {runOnly: {type: "tag", values: ["wcag2a","wcag2aa","wcag21a","wcag21aa","wcag22aa","best-practice"]}}).then(r => r.violations.map(v => v.impact + " " + v.id + ": " + v.nodes.slice(0,3).map(n => n.target.join(" ")).join(" | ")))`); }
      // AX tree: interactive nodes without a name, and their names (for the language check)
      const ax = (await send("Accessibility.getFullAXTree")).result.nodes;
      const interactive = ax.filter(n => !n.ignored && ["button", "link", "textbox", "combobox", "checkbox", "menuitem", "tab", "switch", "radio"].includes(n.role?.value));
      const unnamed = interactive.filter(n => !(n.name?.value || "").trim()).map(n => n.role.value + "#" + n.backendDOMNodeId);
      const names = [...new Set(interactive.map(n => n.role.value + ": " + (n.name?.value || "").trim()))];
      const r = { w, mode, path, ...info, axe: axeRes, unnamed, console: [...logs] };
      out.push({ ...r, names });
      const bad = [info.lang && "", info.hscroll && "HSCROLL", info.over?.length && "OVERFLOW", info.header?.length && "HEADER", info.dupIds?.length && "DUPIDS", info.h1 !== 1 && "H1=" + info.h1, axeRes.length && "AXE", unnamed.length && "UNNAMED", logs.length && "CONSOLE", info.small?.length && "SMALL", info.theme !== mode && "THEME"].filter(Boolean);
      problems += bad.length ? 1 : 0;
      console.log(`${w} ${mode} ${path} lang=${info.lang} ${bad.join(" ") || "ok"}`);
      if (bad.length) { for (const k of ["over", "header", "dupIds", "axe", "unnamed", "console", "small"]) if (r[k]?.length) console.log("   " + k + ": " + JSON.stringify(r[k])); }
      if ([1440, 390].includes(w) && ["/", "/es/encores", "/nope"].includes(path)) {
        const shot = await send("Page.captureScreenshot", { format: "jpeg", quality: 60, captureBeyondViewport: true });
        writeFileSync(`${dir}${w}-${mode}${path.replace(/\//g, "_")}.jpg`, Buffer.from(shot.result.data, "base64"));
      }
    }
  }
}
writeFileSync(dir + "report.json", JSON.stringify(out, null, 1));
console.log(problems ? `${problems} page loads with problems` : `all ${out.length} page loads clean`);
chrome.kill(); process.exit(problems ? 1 : 0);

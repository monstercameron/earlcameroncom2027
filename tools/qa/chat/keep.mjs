// What a page can be saved as, three.js with its exporters, links and other apps that start a chat, and the devices that are signed in.
import { mkdtempSync, readdirSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ok, open, base, click, has, text, box, ask, axe, fits, finish, until, wait, param, phone, turns } from "./lib.mjs";

const p = await open("/chat"), word = Math.random().toString(36).slice(2, 7), down = mkdtempSync(join(tmpdir(), "keep-"));
await (await p.browser().target().createCDPSession()).send("Browser.setDownloadBehavior", { behavior: "allow", downloadPath: down, eventsEnabled: true });
const saved = async (re, tries = 200) => { for (let i = 0; i < tries; i++) { const f = readdirSync(down).find(f => re.test(f) && !/crdownload/.test(f)); if (f) return readFileSync(join(down, f)); await wait(100); } return null; };
const show = async t => { if (phone) await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), t); await until(p, t => document.querySelector('[data-ec="doc"] h2')?.innerText === t, t); await wait(400); };
const more = async item => { await click(p, "More for this canvas", '[data-ec="doc"]'); await click(p, "Download"); await click(p, item); };
const inner = async sel => { for (let i = 0; i < 100; i++) { const o = await p.$('[data-ec="doc"] iframe[data-canvas]'), a = o && await o.contentFrame(), e = a && await a.$("main iframe").catch(() => null), f = e && await e.contentFrame(); if (f && await f.$(sel).catch(() => null)) return f; await wait(100); } };

// --- a page as a picture and as a video
const spin = `<!doctype html><title>Spin</title><style>body{margin:0;background:#113355}canvas{display:block;width:100vw;height:100vh}</style><canvas id="c" width="300" height="200"></canvas><script>const x=c.getContext("2d");let n=0;setInterval(()=>{x.fillStyle="hsl("+(n+=9)+" 80% 50%)";x.fillRect(0,0,300,200)},50)</script>`;
await ask(p, `call write_document ${JSON.stringify({ name: "spin", title: "Spin " + word, kind: "html", content: spin })}\nsay There.`); await show("Spin " + word); await inner("canvas"); await wait(500);
await more("Picture (PNG)"); let b = await saved(/\.png$/); ok("a page is saved as a picture", b?.subarray(1, 4).toString() === "PNG" && b.length > 500, b?.length);
await more("Video…"); await until(p, () => !!document.querySelector('[role="dialog"] select, dialog[open] select')); await p.evaluate(() => { const s = [...document.querySelectorAll('[role="dialog"] select, dialog[open] select')].find(x => x.checkVisibility()); s.value = "5"; s.dispatchEvent(new Event("change", { bubbles: true })); s.dispatchEvent(new Event("input", { bubbles: true })); }); await axe(p, "how long a video is"); await click(p, "Record"); b = await saved(/\.(mp4|webm)$/, 250); ok("and as a video", b?.length > 5000 && (/ftyp/.test(b.subarray(4, 8).toString("latin1")) || b[0] === 0x1a), b?.length); if (phone) await click(p, "Close the canvas");

// --- three.js and its exporters
const cube = `<!doctype html><title>Cube</title><script type="module">import * as THREE from "three"; import { OrbitControls } from "three/addons/controls/OrbitControls.js"; import { STLExporter } from "three/addons/exporters/STLExporter.js";
const m = new THREE.Mesh(new THREE.BoxGeometry(1, 2, 3), new THREE.MeshNormalMaterial()); m.updateMatrixWorld(); document.body.dataset.stl = new STLExporter().parse(m); document.body.dataset.orbit = typeof OrbitControls;</script>`;
await ask(p, `call write_document ${JSON.stringify({ name: "cube", title: "Cube " + word, kind: "html", content: cube })}\nsay There.`); await show("Cube " + word);
const f = await inner("body[data-orbit]"); ok("three.js comes with its exporters and controls", await f?.evaluate(() => document.body.dataset.orbit === "function" && /^solid[^]*facet normal[^]*endsolid/.test(document.body.dataset.stl) && document.body.dataset.stl.match(/facet normal/g).length === 12)); if (phone) await click(p, "Close the canvas");

// --- a link that writes the message
await p.goto(base + "/chat?ask=" + encodeURIComponent("say from a link " + word), { waitUntil: "domcontentloaded" }); await until(p, w => document.querySelector('[data-ec="composer"] textarea')?.value.includes(w), word); await wait(600);
ok("a link writes a message and doesn't send it", (await box(p)) === "say from a link " + word && (await turns(p)).length === 0 && (await param(p, "ask")) === null); await axe(p, "a message from a link");

// --- shared from another app
await p.evaluate(w => { const f = document.createElement("form"), t = (n, v) => { const i = document.createElement("textarea"); i.name = n; i.value = v; f.append(i); }; f.method = "post"; f.enctype = "multipart/form-data"; f.action = "/chat/share"; t("title", "An article " + w); t("text", "Look at this"); t("url", "https://example.org/" + w); const i = document.createElement("input"); i.type = "file"; i.name = "files"; const d = new DataTransfer(); d.items.add(new File(["shared words"], `shared-${w}.txt`, { type: "text/plain" })); i.files = d.files; f.append(i); document.body.append(f); f.submit(); }, word);
ok("what another app shares is a message to finish", await until(p, w => { const c = document.querySelector('[data-ec="composer"]'); return c?.querySelector("textarea").value.includes("https://example.org/" + w) && c.innerText.includes(`shared-${w}.txt`); }, word), await text(p, '[data-ec="composer"]')); ok("which wasn't sent", (await turns(p)).length === 0);

// --- signed in on
await p.goto(base + "/chat?view=settings", { waitUntil: "domcontentloaded" }); await until(p, () => /This device/.test(document.querySelector('[data-ec="logins"]')?.innerText));
ok("this device is among those signed in", /This device\. Signed in on/.test(await text(p, '[data-ec="logins"]')), await text(p, '[data-ec="logins"]')); await axe(p, "the settings"); await fits(p, "the settings");
await finish();

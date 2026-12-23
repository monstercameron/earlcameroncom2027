// What can be done with the pieces of a reply (code, tables, diagrams,
// drafts, citations, files) and with a canvas of every kind.
import { ok, open, click, find, has, text, ask, idle, param, axe, fits, finish, until, wait, phone, base, box } from "./lib.mjs";
import { writeFileSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const p = await open();
const down = mkdtempSync(join(tmpdir(), "chat-"));
await (await p.createCDPSession()).send("Browser.setDownloadBehavior", { behavior: "allow", downloadPath: down });
const saved = async re => { for (let i = 0; i < 80; i++) { const f = readdirSync(down).find(f => re.test(f) && !/crdownload/.test(f)); if (f) return readFileSync(join(down, f)); await wait(100); } return null; };
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const dialog = '[role="dialog"]';
const last = '[data-ec="turn"]';
const md = s => "say " + s.replaceAll("\n", "\\n");
const frame = async re => { for (let i = 0; i < 100; i++) { for (const f of p.frames()) if (re.test(f.url())) return f; await wait(100); } return null; };
const inFrame = async (re, fn) => { for (let i = 0; i < 100; i++) { for (const f of p.frames()) if (re.test(f.url())) { const v = await f.evaluate(fn).catch(() => null); if (v) return v; } await wait(100); } return null; };
const doc = '[data-ec="doc"]';
const closeDoc = async () => { if (await param(p, "a")) { await click(p, "Close the canvas"); await until(p, () => !new URLSearchParams(location.search).get("a")); await wait(500); } };

// --- tables
await ask(p, md("| City | People |\n| --- | ---: |\n| Oslo | 709,037 |\n| Bergen | 291,940 |\n| Aarhus | 1,300 |\n\nThat is all."));
ok("a table has its buttons", await has(p, "Copy table") && await has(p, "Download CSV"));
await click(p, "Download CSV"); ok("saved as CSV", /Oslo,"709,037"/.test(String(await saved(/table.*csv/))));
await click(p, "Full screen", last); await until(p, s => /Bergen/.test(document.querySelector(s)?.innerText || ""), dialog); await wait(300);
await axe(p, "the table dialog"); await shot("table");
await p.evaluate(s => [...document.querySelectorAll(s + " th button, " + s + " th [role=button]")].find(x => /People/.test(x.innerText)).click(), dialog); await wait(300);
ok("sorted as numbers", await until(p, s => { const t = document.querySelector(s).innerText; return t.indexOf("Aarhus") < t.indexOf("Bergen") && t.indexOf("Bergen") < t.indexOf("Oslo"); }, dialog), await text(p, dialog));
await p.keyboard.press("Escape"); await wait(400);

// --- code
await ask(p, md("Run this:\n\n```js\nfor (let i = 0; i < 3; i++) console.log(\"line\", i)\n```"));
await click(p, "Open", last); await until(p, s => !!document.querySelector(s + " textarea"), dialog); await click(p, "Run", dialog);
ok("code runs", /line 0\nline 1\nline 2/.test(await inFrame(/canvas\/run/, () => document.querySelector("#out")?.innerText.includes("line 2") && document.querySelector("#out").innerText)));
await wait(300); await axe(p, "the code dialog"); await shot("code");
const setText = async (sel, s) => { await p.focus(sel); await p.evaluate((sel, s) => { const t = document.querySelector(sel); t.select(); document.execCommand("insertText", false, s); }, sel, s); await wait(200); };
await setText(dialog + ' textarea[name="code"]', "while (true) {}"); await click(p, "Run", dialog); await wait(800);
await click(p, "Stop", dialog); ok("an endless loop can be stopped", await until(p, () => !document.querySelector("iframe[data-bench]")));
await setText(dialog + ' textarea[name="code"]', "console.log('changed')"); await click(p, "Save in the reply", dialog);
ok("a change is kept in the reply", await until(p, () => /changed/.test([...document.querySelectorAll('[data-ec="turn"] figure')].at(-1)?.innerText || "")), await text(p, last));
await ask(p, md("```html\n<h1>Hi</h1><script>document.body.append('it ran'); nope()</script>\n```"));
await click(p, "Open", last);
ok("a page runs in the dialog", await inFrame(/canvas\/run/, () => /it ran/.test(document.body?.innerText)));
ok("and its mistake is told", await until(p, s => /nope is not defined/.test(document.querySelector(s)?.innerText || ""), dialog), await text(p, dialog));
await click(p, "Open on a canvas", dialog);
ok("code goes to a canvas", await until(p, () => !!new URLSearchParams(location.search).get("a")) && await inFrame(/canvas\/[\w-]+\/page/, () => /it ran/.test(document.body?.innerText)));
ok("which says what is wrong", await until(p, s => /nope is not defined/.test(document.querySelector(s)?.innerText || ""), doc), await text(p, doc));
await wait(400); await axe(p, "a canvas with a mistake"); await shot("mistake");
await closeDoc();

// --- diagrams, charts and drafts
await ask(p, md("```mermaid\nflowchart LR\n  A[Idea] --> B[Plan]\n```\n\nAnd:\n\n```vega-lite\n{\"data\":{\"values\":[{\"a\":\"x\",\"b\":3},{\"a\":\"y\",\"b\":5}]},\"mark\":\"bar\",\"encoding\":{\"x\":{\"field\":\"a\"},\"y\":{\"field\":\"b\",\"type\":\"quantitative\"}}}\n```"));
ok("Mermaid draws", await inFrame(/draw\/mermaid/, () => /Idea/.test(document.querySelector("#out svg")?.textContent)));
ok("Vega-Lite draws", await inFrame(/draw\/vega-lite/, () => !!document.querySelector("#out svg")));
await wait(600);
ok("frames fit what they hold", await p.evaluate(() => [...document.querySelectorAll("iframe[data-draw]")].every(f => f.style.height && parseFloat(f.style.height) > 60)), await p.evaluate(() => [...document.querySelectorAll("iframe[data-draw]")].map(f => f.style.height)));
await fits(p, "diagrams"); await shot("diagrams");
await ask(p, md("```mermaid\nflowchart LR\n  A[[[ --> \n```"));
ok("a broken diagram offers a fix", await until(p, () => !!document.querySelector('figure[data-failed]')) && await has(p, "Ask Glimmer to fix it"));
await ask(p, md("```email\nSubject: Lunch on Friday\n\nHi Ana,\n\nIs Friday still good?\n```"));
ok("a draft can be mailed", await p.evaluate(() => /^mailto:\?.*Lunch%20on%20Friday/.test(document.querySelector('figure[data-md="draft"] a')?.href)));
await click(p, "Edit", '[data-md="draft"]'); await until(p, s => !!document.querySelector(s + ' textarea[name="draft"]'), dialog);
await setText(dialog + ' textarea[name="draft"]', "Subject: Lunch on Monday\n\nHi Ana,\n\nMonday?"); await axe(p, "the draft dialog"); await click(p, "Save in the reply", dialog);
ok("a draft is edited in the reply", await until(p, () => /Lunch on Monday/.test([...document.querySelectorAll('[data-md="draft"]')].at(-1)?.innerText || "")));
await p.reload({ waitUntil: "domcontentloaded" }); await until(p, () => /Lunch on Monday/.test(document.body.innerText)); await wait(500);
ok("and it stays", /Lunch on Monday/.test(await text(p)));
await shot("draft");
await ask(p, `call run_code {"code":"chart({title:'Rain',labels:['Mon','Tue'],series:{mm:[3,5]}})"}\nsay done`);
await click(p, "Save as a picture"); const png = await saved(/chart.*png/); ok("a chart is saved as a picture", png?.[1] === 0x50 && png.length > 2000, png?.length);

// --- citations
await ask(p, `call read_page {"url":"https://example.com/"}\nsay This domain is for use in documentation examples [1].`);
await p.evaluate(() => document.querySelector('[data-md="cite"]')?.scrollIntoView({ block: "center" })); await wait(200);
if (!phone) { await p.hover('[data-md="cite"]'); ok("a citation shows its passage", await until(p, () => /Example Domain[\s\S]*documentation/.test(document.querySelector("#cite-card")?.innerText || "")), await text(p, "#cite-card")); await axe(p, "a citation"); await shot("cite"); await p.keyboard.press("Escape"); ok("Escape hides it", await until(p, () => !document.querySelector("#cite-card"))); await p.mouse.move(5, 5); }

// --- a document
const word = "Heron" + Date.now().toString(36);
await ask(p, `call write_document {"name":"${word}","title":"${word}","kind":"markdown","content":"# ${word}\\n\\nThe first paragraph stays.\\n\\nThe second has $x^2$ and a [link](https://example.com).\\n\\n## Then\\n\\n- [ ] one\\n- [x] two\\n\\n### Last\\n\\n| a | b |\\n| --- | --- |\\n| 1 | 2 |"}\nsay done`);
if (phone) await click(p, word + " Document, version 1");
await until(p, () => !!document.querySelector('[data-ec="doc"] [data-ec="md"]')); await wait(500);
await axe(p, "a document"); await shot("doc");
await click(p, "Edit", doc); await until(p, () => !!document.querySelector("[data-rich]")); await wait(300);
await axe(p, "the editor");
await p.evaluate(() => { const e = [...document.querySelectorAll("[data-rich] p")].find(x => /second/.test(x.innerText)); const r = document.createRange(); r.selectNodeContents(e); r.collapse(false); const s = getSelection(); s.removeAllRanges(); s.addRange(r); });
await p.keyboard.type(" More."); await p.keyboard.press("Enter"); await p.keyboard.type("A new one.");
await p.evaluate(() => { const e = [...document.querySelectorAll("[data-rich] p")].find(x => /^A new one/.test(x.innerText)); getSelection().selectAllChildren(e); });
await click(p, "Bold", doc); await p.evaluate(() => document.querySelector("[data-rich] input").click());
ok("it saves as one types", await until(p, () => /Saved/.test(document.querySelector('[role="toolbar"]')?.innerText || "")), await text(p, '[role="toolbar"]')); await shot("editor");
await click(p, "Done", doc); await until(p, () => !document.querySelector("[data-rich]")); await wait(500);
const id = await param(p, "a");
const src = async () => p.evaluate(async id => (await fetch(`/canvas/${id}/download`)).text(), id);
const got = await src();
ok("the Markdown is kept", got === `# ${word}\n\nThe first paragraph stays.\n\nThe second has $x^2$ and a [link](https://example.com). More.\n\n**A new one.**\n\n## Then\n\n- [x] one\n- [x] two\n\n### Last\n\n| a | b |\n| --- | --- |\n| 1 | 2 |`, got);
await click(p, "Changes", doc); ok("changes are shown", await until(p, () => [...document.querySelectorAll('[data-op="+"]')].some(x => /A new one/.test(x.innerText)))); await axe(p, "changes"); await shot("changes");
await click(p, "Changes", doc); await wait(300);
await p.evaluate(() => { const e = [...document.querySelectorAll('[data-ec="doc"] [data-ec="md"] p')].find(x => /first paragraph/.test(x.innerText)); getSelection().selectAllChildren(e); });
ok("a selected passage can be worked on", await until(p, () => /first paragraph stays/.test(document.querySelector('[data-ec="doc-ask"]')?.innerText || ""))); await axe(p, "a passage"); await shot("passage");
await click(p, "Add a note", '[data-ec="doc-ask"]'); await until(p, s => !!document.querySelector(s + " input"), dialog); await p.type(dialog + " input", "Say why it stays."); await p.keyboard.press("Enter");
ok("a note", await until(p, () => /Say why it stays/.test(document.querySelector('[aria-label="Notes"]')?.innerText || ""))); await axe(p, "notes"); await shot("notes");
ok("marked in the text", await p.evaluate(() => CSS.highlights.get("ec-notes")?.size === 1));
await click(p, "Mark as done", doc); ok("done", await until(p, () => /You, done/.test(document.querySelector('[aria-label="Notes"]')?.innerText || "")));
await click(p, "Older", doc); await until(p, () => !/A new one/.test(document.querySelector('[data-ec="doc"] [data-ec="md"]')?.innerText || "A new one")); await click(p, "Restore this version", doc);
ok("an old version is restored", await until(p, () => /3 of 3/.test(document.querySelector('[data-ec="doc"]').innerText)) && !/A new one/.test(await src()));
for (const [as, magic] of [["docx", "PK"], ["pdf", "%PDF"], ["html", "<!do"]]) ok("saved as " + as, (await p.evaluate(async (id, as) => (await (await fetch(`/canvas/${id}/download?as=${as}`)).text()).slice(0, 4), id, as)).startsWith(magic));
await click(p, "More for this canvas"); await click(p, "Contents"); ok("the contents of a document", await until(p, s => /Then\s+Last/.test(document.querySelector(s)?.innerText || ""), dialog)); await p.keyboard.press("Escape"); await wait(300);
await click(p, "More for this canvas"); await click(p, "Duplicate"); ok("a copy", await until(p, () => /\(copy\)/.test(document.querySelector('[data-ec="doc"] h2')?.innerText || "")));
if (!phone) { await click(p, "Fill the window", doc); await wait(700); ok("it fills the window", await p.evaluate(() => document.querySelector('[data-ec="doc"]').getBoundingClientRect().width === innerWidth)); await axe(p, "a full window"); await click(p, "Fill the window", doc); }
await closeDoc();

// --- the other kinds
const make = async (kind, content, more = {}) => { await ask(p, `call write_document ${JSON.stringify({ name: kind + word, title: kind + " " + word, kind, ...more, content })}\nsay done`); if (phone && !more.inline) { await p.evaluate(t => [...document.querySelectorAll('[data-ec="turn"] button')].filter(x => x.innerText.startsWith(t)).at(-1).click(), kind + " " + word); } await wait(500); };
await make("react", `import { useState } from "react";\nimport { BarChart, Bar, XAxis } from "recharts";\nimport { Heart } from "lucide-react";\nexport default function App() { const [n, set] = useState(0); return <main className="p-4"><button className="rounded bg-blue-700 text-white" onClick={() => set(n + 1)}>count {n}</button><Heart/><BarChart width={200} height={100} data={[{a: 1}]}><XAxis/><Bar dataKey="a"/></BarChart></main> }`);
ok("React runs", await inFrame(/\/page/, () => { const b = document.querySelector("button"); if (!b) return false; if (b.innerText === "count 0") b.click(); return b.innerText === "count 1" && !!document.querySelector("svg.lucide-heart, svg.lucide") && !!document.querySelector(".recharts-surface") && getComputedStyle(b).borderRadius !== "0px"; }), await text(p, doc)); await shot("react");
ok("without a mistake", !/has a problem/.test(await text(p, doc)), await text(p, doc)); await closeDoc();
await make("slides", "# One\n\n- a\n- b\n\nNotes: say hello\n\n---\n\n## Two\n\nThe end");
ok("slides", await inFrame(/\/embed/, () => document.querySelectorAll("[data-slide]").length === 2)); await axe(p, "slides"); await shot("slides"); await closeDoc();
await make("sheet", "Item,Cost\nTea,3\nCake,4.5\nTotal,=SUM(B2:B3)");
ok("a sheet adds up", await inFrame(/\/embed/, () => /7\.5/.test(document.querySelector("[data-sheet]")?.innerText)));
const sheet = await frame(/\/embed/); await sheet.evaluate(() => { const c = document.querySelector('[data-r="1"][data-c="1"]'); c.focus(); getSelection().selectAllChildren(c); document.execCommand("insertText", false, "10"); c.blur(); });
ok("and again after a change", await inFrame(/\/embed/, () => /14\.5/.test(document.querySelector("[data-sheet]")?.innerText))); await axe(p, "a sheet"); await shot("sheet"); await closeDoc();
await make("diagram", "sequenceDiagram\n  A->>B: hello", { lang: "mermaid" });
ok("a diagram", await inFrame(/\/page/, () => /hello/.test(document.querySelector("#out svg")?.textContent))); await closeDoc();
await make("html", "<button onclick=\"glimmer.ask('say hi').then(t=>document.body.append('['+t+']'))\">Ask</button><button onclick=\"glimmer.send('from the page')\">Send</button><p style='height:500px'>tall</p>", { inline: true });
ok("a page in the reply", await until(p, () => parseFloat(document.querySelector('[data-ec="inline"] iframe')?.style.height) > 500), await p.evaluate(() => document.querySelector('[data-ec="inline"]')?.outerHTML.slice(0, 300)));
ok("which didn't open beside it", !await param(p, "a")); await axe(p, "a page in the reply"); await shot("inline");
await inFrame(/\/page/, () => { [...document.querySelectorAll("button")][0].click(); return true; });
ok("it can ask the model", await inFrame(/\/page/, () => /\[.+\]/.test(document.body.innerText)));
await inFrame(/\/page/, () => { [...document.querySelectorAll("button")][1].click(); return true; });
ok("and write a message, which isn't sent", await until(p, () => document.querySelector('[data-ec="composer"] textarea').value === "from the page"), await box(p));

// --- a file to look into
writeFileSync(join(down, "notes.md"), "# Inside\n\nThe **file** says hello.");
const [pick] = await Promise.all([p.waitForFileChooser({ timeout: 5000 }), p.evaluate(() => document.querySelector('[data-ec="composer"] input[type="file"]').click())]);
await pick.accept([join(down, "notes.md")]); await until(p, () => /notes\.md/.test(document.querySelector('[data-ec="composer"]').innerText));
await click(p, "notes.md", '[data-ec="composer"]'); ok("a file opens to read", await until(p, s => /The file says hello/.test(document.querySelector(s)?.innerText || ""), dialog)); await axe(p, "a file"); await shot("file"); await p.keyboard.press("Escape"); await wait(300);

// --- the library
await p.goto(base + "/chat?view=documents", { waitUntil: "domcontentloaded" }); await until(p, () => /canvas/.test(document.querySelector("main")?.innerText || "")); await wait(600);
await p.focus('main input[name="filter"]'); await p.keyboard.type(word);
ok("the library is filtered", await until(p, () => /[678] canvases/.test(document.querySelector("main").innerText)), (await text(p, "main")).slice(0, 300)); await axe(p, "the library"); await shot("library");
await click(p, "Select", "main"); await p.evaluate(() => { for (const x of document.querySelectorAll('main [role="checkbox"], main input[type="checkbox"]')) x.click(); });
await click(p, "Delete the selected", "main"); await click(p, "Delete", "main");
ok("many are deleted at once", await until(p, () => /0 canvases/.test(document.querySelector("main").innerText) || !document.querySelector('main input[name="filter"]')?.value), (await text(p, "main")).slice(0, 300));
rmSync(down, { recursive: true });
await finish();

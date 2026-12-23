// A spreadsheet: one table per sheet. The owner can change it; the server
// does the work and answers with the tables as they are then. Everyone can
// go through the sheets and filter the rows.
(() => {
  const c = CONFIG, said = document.querySelector("[data-said]"), tools = document.querySelector("[data-tools-row]");
  let grid, tabs, panes, now = 0;
  // sel is the chosen range: the cell it was begun at, and the one it goes to.
  let sel = null, clip = null, busy = false;
  const filters = {};
  const tables = () => panes.map(p => p.querySelector("[data-sheet]"));
  const cell = (r, k, s = now) => tables()[s]?.querySelector('td[data-r="' + r + '"][data-c="' + k + '"]');
  const letter = k => { let s = ""; for (k++; k > 0; k = Math.floor((k - 1) / 26)) s = String.fromCharCode(65 + (k - 1) % 26) + s; return s; };
  const at = td => [+td.dataset.r, +td.dataset.c];
  const box = () => sel && { r0: Math.min(sel.a[0], sel.b[0]), c0: Math.min(sel.a[1], sel.b[1]), r1: Math.max(sel.a[0], sel.b[0]), c1: Math.max(sel.a[1], sel.b[1]) };
  const many = () => sel && (sel.a[0] !== sel.b[0] || sel.a[1] !== sel.b[1]);
  const size = () => { const t = tables()[now]; return [t.querySelectorAll("tbody tr").length, t.querySelectorAll("[data-col]").length]; };
  const numeric = v => { const n = parseFloat(String(v).replace(/[$€£,% ]/g, "")); return /^[-+$€£]*[\d.,]+\s*%?$/.test(String(v).trim()) ? n : NaN; };
  const store = window.sessionStorage && (() => { try { sessionStorage.getItem("x"); return sessionStorage; } catch { return null; } })();

  // How cells look comes as data: the page's policy allows no style
  // attributes.
  const paint = td => {
    const bg = td.dataset.bg || "", n = parseInt(bg.slice(1), 16);
    const lum = [n >> 16, (n >> 8) & 255, n & 255].map(x => (x /= 255) <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4);
    const light = bg && lum[0] * 0.2126 + lum[1] * 0.7152 + lum[2] * 0.0722 > 0.183;
    td.style.backgroundColor = bg;
    td.style.color = td.dataset.fg || (bg ? (light ? "#111" : "#fff") : "");
  };

  // A sheet that comes from a connector has a button to get it again.
  const sourced = () => {
    const b = tools.querySelector('[data-do="source"]'), s = source();
    if (!b) return;
    b.hidden = !s;
    if (s) b.title = "Get the rows again from " + s.tool.replace(/^mcp_/, "").replaceAll("_", " ");
  };
  const pick = i => {
    now = Math.max(0, Math.min(i, panes.length - 1));
    tabs.forEach((t, n) => { t.setAttribute("aria-selected", n === now); t.tabIndex = n === now ? 0 : -1; });
    panes.forEach((p, n) => { p.hidden = n !== now; });
    store?.setItem("sheet " + c.id, now);
    sourced();
    sift();
    lay();
    show();
    seek();
  };

  // dress gives the cells what the server leaves out: where they are, what
  // they hold, and for the owner that they can be written in.
  const dress = root => root.querySelectorAll("tbody").forEach(body => [...body.rows].forEach((tr, r) => [...tr.cells].forEach((td, i) => {
    if (!i) return;
    td.dataset.r = r;
    td.dataset.c = i - 1;
    td.dataset.v = td.textContent;
    if ("k" in td.dataset) be(td);
    if (!c.owner) return;
    td.dataset.f ??= td.textContent;
    be(td);
    td.spellcheck = false;
    td.setAttribute("aria-label", letter(i - 1) + (r + 1));
  })));
  // be makes a cell a box to tick, one with choices, or one to write in.
  const be = td => {
    const box = "k" in td.dataset, list = c.owner && "l" in td.dataset;
    if (!c.owner && !box) return;
    td.setAttribute("role", box ? "checkbox" : list ? "combobox" : "textbox");
    box ? td.setAttribute("aria-checked", td.textContent === "☑") : td.removeAttribute("aria-checked");
    list ? (td.setAttribute("aria-expanded", "false"), td.setAttribute("aria-haspopup", "listbox")) : (td.removeAttribute("aria-expanded"), td.removeAttribute("aria-haspopup"));
    if (!c.owner) { td.setAttribute("aria-disabled", "true"); td.setAttribute("aria-label", letter(+td.dataset.c) + (+td.dataset.r + 1)); return; }
    td.contentEditable = box ? "false" : "plaintext-only";
    box ? td.tabIndex = 0 : td.removeAttribute("tabindex");
  };

  // lay gives the columns their widths, and keeps the first rows and
  // columns in view, if the sheet says so.
  const sheet = new CSSStyleSheet();
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
  const wide = w => Math.round(w * 8 + 14), narrow = px => Math.max(1, Math.round((px - 14) / 0.8) / 10);
  // Cells with a note have a mark in the corner.
  let noted = c.noted || [];
  const noteAt = m => {
    const x = /^Cells? ([A-Z]+)(\d+)(?::([A-Z]+)(\d+))? of the sheet “(.*)”$/.exec(m.at);
    if (!x || x[5] !== tables()[now].dataset.name) return null;
    const col = s => [...s].reduce((n, ch) => n * 26 + ch.charCodeAt(0) - 64, 0) - 1;
    return { r0: x[2] - 1, c0: col(x[1]), r1: (x[4] || x[2]) - 1, c1: col(x[3] || x[1]) };
  };
  addEventListener("message", e => {
    const l = chat.inside && e.source === parent && e.origin === location.origin && e.data?.canvasDo?.notes;
    if (l) { noted = l; lay(); }
  });
  const lay = drag => {
    const t = tables()[now], id = "#" + t.id + " ", css = [], widths = JSON.parse(t.dataset.widths || "{}"), [rows, cols] = JSON.parse(t.dataset.frozen || "[0,0]");
    const heads = [...t.querySelectorAll("[data-col]")];
    heads.forEach((h, k) => {
      const px = drag?.k === k ? drag.px : widths[letter(k)] && wide(widths[letter(k)]);
      if (px) css.push(id + "tr>:nth-child(" + (k + 2) + "){box-sizing:border-box;width:" + px + "px;min-width:" + px + "px;max-width:" + px + "px}", id + "td:nth-child(" + (k + 2) + "):not([data-wr],:focus){white-space:pre;overflow:hidden;text-overflow:ellipsis}");
    });
    css.push(id + "td[data-wr]{white-space:pre-wrap}");
    for (const b of noted.map(noteAt)) if (b) css.push(id + "tbody tr:nth-child(" + (b.r0 + 1) + ") td:nth-child(" + (b.c1 + 2) + "){background-image:linear-gradient(225deg,light-dark(#B45309,#FBBF24) 7px,transparent 7.5px)}");
    sheet.replaceSync(css.join(""));
    const high = x => x.getBoundingClientRect().height, across = x => x.getBoundingClientRect().width;
    let top = high(t.tHead ?? t.querySelector("thead")), left = across(t.querySelector("thead td"));
    const pad = () => sheet.replaceSync([...css, "#" + t.id + "{scroll-padding:" + top + "px 0 0 " + left + "px}"].join(""));
    if (!rows && !cols) return pad();
    const still = "position:sticky;background-color:var(--bg);";
    [...t.querySelectorAll("tbody tr")].slice(0, rows).forEach((tr, r) => {
      if (top + high(tr) > t.clientHeight * 0.6) return;
      css.push(id + "tbody tr:nth-child(" + (r + 1) + ")>*{" + still + "top:" + top + "px;z-index:2}", id + "tbody tr:nth-child(" + (r + 1) + ")>th{z-index:4}");
      top += high(tr);
      if (r === rows - 1) css.push(id + "tbody tr:nth-child(" + (r + 1) + ")>*{border-bottom:2px solid var(--soft)}");
    });
    heads.slice(0, cols).forEach((h, k) => {
      if (left + across(h) > t.clientWidth * 0.6) return;
      const n = "nth-child(" + (k + 2) + ")";
      css.push(id + "tbody td:" + n + "{" + still + "left:" + left + "px;z-index:1}", id + "thead tr:first-child>:" + n + "{left:" + left + "px;z-index:3}");
      for (let r = 0; r < rows; r++) css.push(id + "tbody tr:nth-child(" + (r + 1) + ")>:" + n + "{z-index:3}");
      left += across(h);
      if (k === cols - 1) css.push(id + "tr>:" + n + "{border-right:2px solid var(--soft)}");
    });
    css.push(id + "thead tr>:first-child{z-index:5}", id + "thead :is(th,td){z-index:3}");
    pad();
  };
  addEventListener("resize", () => lay());
  const setup = () => {
    grid = document.querySelector("[data-grid]");
    if (!grid.querySelector("td[data-r]")) dress(grid);
    if (c.owner) grid.querySelectorAll("[data-col]").forEach(h => { if (!h.firstElementChild) h.append(Object.assign(document.createElement("span"), { title: "Drag to change the width; press twice to fit" })), h.lastChild.dataset.grip = ""; });
    tabs = [...grid.querySelectorAll("[data-tab]")];
    panes = [...grid.querySelectorAll("[data-pane]")];
    grid.querySelectorAll("td[data-bg],td[data-fg]").forEach(paint);
    tabs.forEach((t, i) => {
      t.onclick = () => { sel = null; pick(i); };
      t.onkeydown = e => {
        const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
        if (!d) return;
        sel = null;
        pick((i + d + tabs.length) % tabs.length);
        tabs[now].focus();
      };
    });
  };

  // Filtering hides the rows that don't fit; the first row is the heading.
  const fits = (v, f) => {
    const m = /^\s*(>=|<=|>|<|=)\s*(.+)$/.exec(f);
    if (!m) return v.toLowerCase().includes(f.trim().toLowerCase());
    const x = numeric(v), y = numeric(m[2]);
    if (m[1] === "=") return x === y || v.trim().toLowerCase() === m[2].trim().toLowerCase();
    if (isNaN(x) || isNaN(y)) return false;
    return { ">": x > y, "<": x < y, ">=": x >= y, "<=": x <= y }[m[1]];
  };
  const sift = () => {
    const t = tables()[now], on = filters[now];
    let row = t.querySelector("[data-filter]");
    if (on && !row) {
      row = document.createElement("tr");
      row.dataset.filter = "";
      row.append(document.createElement("td"));
      t.querySelectorAll("[data-col]").forEach((h, k) => {
        const th = document.createElement("th"), f = document.createElement("input");
        f.value = on[k] || "";
        f.setAttribute("aria-label", "Show rows where " + (cell(0, k)?.dataset.v || cell(0, k)?.textContent || "column " + h.textContent) + " has");
        f.oninput = () => { on[k] = f.value; sift(); };
        th.append(f);
        row.append(th);
      });
      t.querySelector("thead").append(row);
    }
    if (!on) row?.remove();
    let shown = 0, all = 0;
    t.querySelectorAll("tbody tr").forEach((tr, r) => {
      const cells = [...tr.querySelectorAll("td")], v = td => td === document.activeElement ? td.dataset.v ?? "" : td.textContent;
      const ok = r === 0 || !on || on.every((f, k) => !f?.trim() || !cells[k] || fits(v(cells[k]), f));
      tr.hidden = !ok;
      if (r && cells.some(td => v(td) !== "")) { all++; if (ok) shown++; }
    });
    tools.querySelector('[data-do="filter"]')?.setAttribute("aria-pressed", !!on);
    if (on?.some(f => f?.trim())) said.textContent = shown + " of " + all + " rows";
    else if (/ of \d+ rows$/.test(said.textContent)) said.textContent = "";
  };
  const filter = () => {
    filters[now] = filters[now] ? null : Array(size()[1]).fill("");
    sift();
    tables()[now].querySelector("[data-filter] input")?.focus();
  };

  // trace marks the cells that a formula names, and returns their names.
  const trace = f => {
    const body = tables()[now].querySelector("tbody").rows; // looking each cell up is slow for whole columns
    grid.querySelectorAll("[data-ref]").forEach(x => { delete x.dataset.ref; });
    if (!f?.startsWith("=")) return [];
    const [rows, cols] = size(), named = new Set(), names = tables().map(t => t.dataset.name.toLowerCase());
    const col = s => [...s.toUpperCase()].reduce((n, ch) => n * 26 + ch.charCodeAt(0) - 64, 0) - 1;
    // A text comes first, so that what looks like a cell in it is passed over.
    for (const m of f.matchAll(/"[^"]*"|(?:('(?:[^']|'')+'|[\p{L}_][\p{L}\p{N}_.]*)!)?(?<![\p{L}\p{N}_.$])(?:\$?([A-Z]{1,3})\$?(\d+)(?::\$?([A-Z]{1,3})\$?(\d+))?|\$?([A-Z]{1,3}):\$?([A-Z]{1,3})|\$?(\d+):\$?(\d+))(?![\p{L}\p{N}_(!])/giu)) {
      if (m[0][0] === '"') continue;
      named.add(m[0].replaceAll("$", ""));
      const s = m[1] ? names.indexOf(m[1].replace(/^'|'$/g, "").replaceAll("''", "'").toLowerCase()) : now;
      if (s !== now) continue;
      const [a, b, r, q] = m[2] ? [col(m[2]), col(m[4] || m[2]), m[3] - 1, (m[5] || m[3]) - 1] : m[6] ? [col(m[6]), col(m[7]), 0, rows - 1] : [0, cols - 1, m[8] - 1, m[9] - 1];
      for (let i = Math.max(0, Math.min(r, q)); i <= Math.min(rows - 1, Math.max(r, q)); i++) for (let k = Math.max(0, Math.min(a, b)); k <= Math.min(cols - 1, Math.max(a, b)); k++) { const td = body[i]?.cells[k + 1]; if (td) td.dataset.ref = ""; }
    }
    return [...named];
  };
  const source = () => { const t = tables()[now]; return t.dataset.source && JSON.parse(t.dataset.source); };
  const uses = l => l.length ? "This uses " + l.slice(0, 6).join(", ") + (l.length > 6 ? " and " + (l.length - 6) + " more" : "") + "." : "";
  // show marks the chosen cells and says what they come to.
  const hint = () => grid.querySelector("[data-hint]");
  let hintText = "";
  const show = () => {
    grid.querySelectorAll("[data-sel]").forEach(x => { delete x.dataset.sel; });
    const h = hint();
    if (h && !hintText) hintText = h.textContent;
    const b = box();
    if (h) h.textContent = hintText;
    const first = b && cell(b.r0, b.c0), named = trace(!b || many() ? "" : first?.dataset.f);
    if (!b) return;
    if (h && named.length) h.textContent = uses(named);
    const about = noted.filter(m => { const n = noteAt(m); return n && b.r0 >= n.r0 && b.r0 <= n.r1 && b.c0 >= n.c0 && b.c0 <= n.c1; }).map(m => m.text);
    if (about.length) said.textContent = "Note: " + about.join(" / ");
    else if (said.textContent.startsWith("Note: ")) said.textContent = "";
    for (const k of ["bold", "italic"]) tools.querySelector('[data-do="' + k + '"]')?.setAttribute("aria-pressed", k[0] in (first?.dataset || {}));
    if (!many()) return;
    const nums = [];
    let filled = 0;
    tables()[now].querySelectorAll("tbody tr").forEach((tr, r) => {
      if (r < b.r0 || r > b.r1 || tr.hidden) return;
      tr.querySelectorAll("td").forEach((td, k) => {
        if (k < b.c0 || k > b.c1) return;
        td.dataset.sel = "";
        const v = td.dataset.v ?? "";
        if (v !== "") filled++;
        const n = numeric(td.dataset.x ?? v);
        if (!isNaN(n)) nums.push(n);
      });
    });
    const tidy = n => (Math.round(n * 1e6) / 1e6).toLocaleString("en-US");
    const sum = nums.reduce((x, y) => x + y, 0);
    if (h) h.textContent = letter(b.c0) + (b.r0 + 1) + ":" + letter(b.c1) + (b.r1 + 1) + ". " + (nums.length ? "Sum " + tidy(sum) + ", average " + tidy(sum / nums.length) + ", " : "") + filled + " filled";
  };

  // take puts the server's tables on the page. Where a table has the same
  // shape, and nothing moved, only its cells change, so that the one being
  // typed in stays.
  const copied = ["f", "v", "x", "n", "b", "i", "a", "bg", "fg", "wr", "bo", "k", "l"];
  const take = (html, out) => {
    if (out?.noted) noted = out.noted;
    const t = document.createElement("template");
    t.innerHTML = html;
    const nu = t.content.firstElementChild;
    dress(nu);
    const tds = x => [...x.querySelectorAll("td")];
    const shape = g => [...g.querySelectorAll("[data-pane]")].map(p => p.querySelector("[data-sheet]").dataset.name + " " + p.querySelectorAll("tbody tr").length + " " + p.querySelectorAll("[data-col]").length).join("\n");
    const on = document.activeElement?.closest?.("td[data-r]");
    if (shape(nu) === shape(grid) && !out?.went) {
      const news = tds(nu);
      tds(grid).forEach((td, i) => {
        const n = news[i], clean = td.textContent === (td.dataset.f ?? "");
        let same = true;
        for (const k of copied) if (td.dataset[k] !== n.dataset[k]) { same = false; if (k in n.dataset) td.dataset[k] = n.dataset[k]; else delete td.dataset[k]; }
        for (const k of ["colSpan", "rowSpan", "hidden"]) if (td[k] !== n[k]) td[k] = n[k];
        if (same && (td === on || td.textContent === n.textContent)) return;
        const kind = ["k", "l"].some(k => (k in td.dataset) !== (td.getAttribute("role") === { k: "checkbox", l: "combobox" }[k]));
        if (td !== on || "k" in td.dataset) td.textContent = n.textContent;
        else if (clean) td.textContent = n.dataset.f;
        if (kind || "k" in td.dataset) be(td);
        paint(td);
      });
      const shapes = [...nu.querySelectorAll("[data-sheet]")];
      tables().forEach((x, i) => { for (const k of ["widths", "frozen", "lists", "source"]) if (k in shapes[i].dataset) x.dataset[k] = shapes[i].dataset[k]; else delete x.dataset[k]; });
      lay();
      sourced();
      const was = [...grid.querySelectorAll("[data-pane]")];
      [...nu.querySelectorAll("[data-pane]")].forEach((p, i) => {
        was[i].querySelector("[data-charts]")?.remove();
        const ch = p.querySelector("[data-charts]");
        if (ch) was[i].append(ch);
      });
    } else {
      const spots = tables().map(x => [x.scrollLeft, x.scrollTop]), kept = on && { at: at(on), text: on.textContent, dirty: on.textContent !== (on.dataset.f ?? "") };
      // Where the cells went that the owner is at.
      const w = out?.went, went = p => { if (w?.tabs[now] < 0) return [-1, -1]; const l = w?.rows[now], k = w?.cols[now], f = (l, i) => !l || i < 0 ? i : i < l.length ? l[i] : i + (l.length && l.at(-1) >= 0 ? l.at(-1) - l.length + 1 : 0); return [f(l, p[0]), f(k, p[1])]; };
      if (kept && (kept.dirty || out?.joined)) kept.at = went(kept.at);
      if (sel && out?.joined) { sel = { a: went(sel.a), b: went(sel.b) }; if (Math.min(...sel.a, ...sel.b) < 0) sel = null; }
      if (w?.tabs[now] >= 0) now = w.tabs[now];
      else now = Math.min(now, nu.querySelectorAll("[data-pane]").length - 1);
      busy = true;
      grid.replaceWith(nu);
      setup();
      tables().forEach((x, i) => { if (spots[i]) [x.scrollLeft, x.scrollTop] = spots[i]; });
      pick(now);
      if (kept?.dirty && Math.min(...kept.at) < 0) said.textContent = "The cell you were typing in was deleted elsewhere. You had typed: " + kept.text;
      const back = kept && cell(...kept.at);
      if (back) {
        back.focus({ preventScroll: true });
        if (!("k" in back.dataset)) back.textContent = kept.dirty ? kept.text : back.dataset.f ?? "";
        getSelection().selectAllChildren(back);
        if (kept.dirty) getSelection().collapseToEnd();
      }
      busy = false;
    }
    sift();
    show();
    seek();
  };

  // Finding: the cells of this sheet that have a text, one after another.
  const bar = document.querySelector("[data-find]"), what = bar.querySelector('[name="find"]'), count = bar.querySelector("output");
  let hits = [], on = -1;
  const seek = step => {
    grid.querySelectorAll("[data-hit]").forEach(x => { delete x.dataset.hit; });
    const w = what.value.toLowerCase();
    if (bar.hidden || !w) { hits = []; on = -1; count.textContent = ""; return; }
    const was = hits[on];
    hits = [...tables()[now].querySelectorAll("tbody td")].filter(td => !td.parentNode.hidden && !("k" in td.dataset) && ((td.dataset.v ?? "").toLowerCase().includes(w) || (td.dataset.f ?? "").toLowerCase().includes(w)));
    if (step) on = hits.length ? (Math.max(on, step > 0 ? on : 0) + step + hits.length) % hits.length : -1;
    else on = was ? Math.min(Math.max(on, 0), hits.length - 1) : -1;
    count.textContent = !hits.length ? "Not in this sheet" : on < 0 ? hits.length + (hits.length === 1 ? " cell" : " cells") : on + 1 + " of " + hits.length;
    if (on < 0) return;
    hits[on].dataset.hit = "";
    if (step) { hits[on].scrollIntoView({ block: "center", inline: "nearest" }); sel = { a: at(hits[on]), b: at(hits[on]) }; show(); }
  };
  const find = () => { bar.hidden = false; what.focus(); what.select(); seek(); };
  const unfind = () => { const [r, k] = sel?.a || [0, 0], back = c.owner && on >= 0; bar.hidden = true; seek(); back ? cell(r, k)?.focus() : tools.querySelector('[data-do="find"]').focus(); };
  what.oninput = () => { hits = []; on = -1; seek(1); };
  bar.addEventListener("keydown", e => {
    if (e.key === "Escape") { e.preventDefault(); unfind(); }
    if (e.key === "Enter" && e.target === what) { e.preventDefault(); seek(e.shiftKey ? -1 : 1); }
  });
  bar.addEventListener("click", e => { const b = e.target.closest("[data-find-go]"); if (b) +b.dataset.findGo ? seek(+b.dataset.findGo) : unfind(); });
  document.addEventListener("keydown", e => { if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "f") { e.preventDefault(); find(); } });

  setup();
  pick(+(store?.getItem("sheet " + c.id) || 0));
  tools.addEventListener("click", e => {
    if (e.target.closest('[data-do="filter"]')) { filter(); lay(); }
    if (e.target.closest('[data-do="find"]')) bar.hidden ? find() : unfind();
  });
  if (!c.owner) return;
  tools.querySelector('[data-do="ask"]').hidden = !chat.can;
  const { post: send, ask, undo, redo } = editor("/canvas/" + c.id + "/sheet", tools, take, c.at, c.text);
  const post = edit => { const Sheet = now; return send({ Sheet, ...edit }); };

  // table makes rows of what a tool gave: a list of things or of rows, alone
  // or as the one list in an object, or a text with commas or tabs.
  const table = out => {
    let d = null;
    try { d = JSON.parse(out.text); } catch {} // it has the names in their order
    if (!d || typeof d !== "object") d = out.data;
    if (d && !Array.isArray(d) && typeof d === "object") {
      const l = Object.values(d).filter(Array.isArray);
      d = l.length === 1 ? l[0] : l.length ? null : [d];
    }
    if (!Array.isArray(d)) return /[,\t].*\n/.test(out.text || "") ? /\t/.test(out.text) ? parse(out.text) : commas(out.text) : null;
    if (!d.length) return [];
    if (d.every(Array.isArray)) return d;
    if (!d.every(x => x && typeof x === "object" && !Array.isArray(x))) return d.map(x => [x]);
    const names = [...new Set(d.flatMap(Object.keys))];
    return [names, ...d.map(x => names.map(n => x[n]))];
  };
  const commas = s => {
    const rows = [[]];
    let v = "", open = false;
    s = s.replace(/\r\n?/g, "\n").replace(/^\n+|\n+$/g, "");
    for (let i = 0; i < s.length; i++) {
      const ch = s[i];
      if (open) {
        if (ch !== '"') v += ch;
        else if (s[i + 1] === '"') { v += ch; i++; } else open = false;
      } else if (ch === '"' && !v) open = true;
      else if (ch === "," || ch === "\n") {
        rows.at(-1).push(v);
        v = "";
        if (ch === "\n") rows.push([]);
      } else v += ch;
    }
    rows.at(-1).push(v);
    return rows;
  };
  const inert = v => { // as a cell: what looks like a formula is only text
    const s = v == null ? "" : typeof v === "object" ? JSON.stringify(v) : String(v);
    return s.startsWith("=") ? '="' + s.replaceAll('"', '""') + '"' : s;
  };
  // refill gets the rows again. What stands to the right of them stays.
  const refill = async (from, ok = "") => {
    if (!from) return;
    const Sheet = now, name = tables()[now].dataset.name;
    said.textContent = "Getting the rows…";
    let r;
    try { r = await (await fetch("/canvas/" + c.id + "/tool", { method: "POST", body: JSON.stringify({ ...from, ok }) })).json(); } catch { r = { error: "The server can't be reached" }; }
    if (r.ask) {
      said.textContent = "";
      const args = Object.entries(r.ask.args || {}).map(([k, v]) => k + ": " + (typeof v === "string" ? v : JSON.stringify(v))).join(", ");
      const v = await ask("This sheet gets its rows with “" + r.ask.title + "” from " + r.ask.connector + (args ? ". It is sent " + args : "") + ".", [{ label: "Use it", name: "ok", options: [["once", "This once"], ["always", "Whenever I press Refresh"]] }], "Get the rows");
      return v && refill(from, v.ok);
    }
    const rows = r.out && table(r.out);
    if (!rows?.length) { said.textContent = r.error || (rows ? "It gave no rows" : "It gave something that isn't a table"); return; }
    if (tables()[Sheet]?.dataset.name !== name) { said.textContent = "The sheets were changed meanwhile. Try again."; return; }
    await send({ Sheet, Do: "refill", Cells: rows.slice(0, 5000).map(r => r.map(inert)) });
    if (rows.length > 5000 && said.textContent.startsWith("Saved")) said.textContent = "Only the first 5,000 of " + rows.length.toLocaleString() + " rows fit";
  };

  // history shows what a cell has held, and puts something of it back.
  const history = async (r, k) => {
    const name = letter(k) + (r + 1);
    let l;
    try { l = await (await fetch("/canvas/" + c.id + "/cell?sheet=" + now + "&row=" + r + "&col=" + k)).json(); } catch { l = null; }
    if (!Array.isArray(l)) { said.textContent = "Its history can't be read now"; return; }
    const d = document.createElement("dialog"), p = document.createElement("p"), ul = document.createElement("ul"), end = document.createElement("button");
    p.id = "was";
    p.textContent = l.length ? "What " + name + " has held" : name + " has always been empty";
    d.setAttribute("aria-labelledby", "was");
    ul.dataset.was = "";
    l.forEach((v, i) => {
      const li = document.createElement("li"), b = document.createElement("b"), s = document.createElement("small");
      b.textContent = v.text || "(empty)";
      s.textContent = v.who + ", " + new Date(v.at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" }) + (v.where ? ", when it was " + v.where : "") + ", version " + v.n;
      li.append(b, s);
      if (i) {
        const back = document.createElement("button");
        back.type = "button";
        back.textContent = "Put back";
        back.onclick = () => { d.close(); post({ Do: "paste", Row: r, Col: k, Cells: [[v.text]] }); };
        li.append(back);
      }
      ul.append(li);
    });
    end.textContent = "Close";
    end.type = "button";
    end.onclick = () => d.close();
    d.append(p, ul, end);
    document.body.append(d);
    d.onclose = () => d.remove();
    d.showModal();
  };

  // commit saves what was typed in a cell.
  const commit = td => {
    if ("k" in td.dataset) return;
    const value = td.textContent.replace(/\n+$/, "");
    if (value === (td.dataset.f ?? "")) { td.textContent = td.dataset.v ?? ""; return; }
    const may = choices(td);
    if (may && value && !value.startsWith("=") && !may.includes(value)) {
      const near = may.find(x => x.toLowerCase() === value.trim().toLowerCase());
      if (!near) { td.textContent = td.dataset.v ?? ""; said.textContent = "“" + value + "” isn't one of the choices"; return; }
      td.textContent = near;
      return commit(td);
    }
    td.dataset.f = value;
    td.dataset.v = value;
    const [r, k] = at(td);
    post({ Do: "paste", Row: r, Col: k, Cells: [[value]] });
  };
  const tick = td => {
    const value = td.textContent === "☑" ? "FALSE" : "TRUE", [r, k] = at(td);
    td.textContent = value === "TRUE" ? "☑" : "☐";
    td.dataset.f = value;
    td.dataset.v = td.textContent;
    td.dataset.k = value === "TRUE" ? "yes" : "";
    be(td);
    post({ Do: "paste", Row: r, Col: k, Cells: [[value]] });
  };

  // The choices of a cell, in a list below it.
  const choices = td => "l" in td.dataset && JSON.parse(tables()[now].dataset.lists || "[]")[td.dataset.l];
  let menu = null;
  const shut = () => { menu?.remove(); menu?.of.setAttribute("aria-expanded", "false"); menu?.of.removeAttribute("aria-controls"); menu?.of.removeAttribute("aria-activedescendant"); menu = null; };
  const point = i => {
    const l = [...menu.children];
    menu.at = (i + l.length) % l.length;
    l.forEach((x, n) => x.setAttribute("aria-selected", n === menu.at));
    l[menu.at].scrollIntoView({ block: "nearest" });
    menu.of.setAttribute("aria-activedescendant", l[menu.at].id);
  };
  const settle = i => { const td = menu.of; td.textContent = choices(td)[i]; shut(); commit(td); getSelection().selectAllChildren(td); };
  const offer = td => {
    shut();
    menu = document.createElement("ul");
    menu.of = td;
    menu.id = "choices";
    menu.dataset.list = "";
    menu.setAttribute("role", "listbox");
    menu.setAttribute("aria-label", "Choices for " + td.getAttribute("aria-label"));
    choices(td).forEach((v, i) => {
      const li = document.createElement("li");
      li.setAttribute("role", "option");
      li.id = "choice" + i;
      li.textContent = v;
      li.onpointerdown = e => e.preventDefault(); // the cell keeps the focus
      li.onmousedown = e => e.preventDefault();
      li.onclick = () => settle(i);
      menu.append(li);
    });
    (document.querySelector("main") || document.body).append(menu);
    const b = td.getBoundingClientRect(), m = menu.getBoundingClientRect(), below = b.bottom + m.height < innerHeight || b.top < m.height;
    menu.style.left = Math.max(4, Math.min(b.left, innerWidth - m.width - 4)) + "px";
    menu.style.top = (below ? b.bottom + 2 : b.top - m.height - 2) + "px";
    td.setAttribute("aria-expanded", "true");
    td.setAttribute("aria-controls", "choices");
    point(Math.max(0, choices(td).indexOf(td.dataset.f)));
  };
  document.addEventListener("scroll", e => { if (menu && e.target !== menu) shut(); }, true);

  const whole = td => { const s = String(getSelection()); return td.textContent === "" || s === td.textContent; };
  const go = (r, k) => {
    const to = cell(r, k);
    if (!to) return;
    to.focus();
    getSelection().selectAllChildren(to);
  };
  const extend = to => {
    const [rows, cols] = size();
    sel.b = [Math.max(0, Math.min(to[0], rows - 1)), Math.max(0, Math.min(to[1], cols - 1))];
    cell(...sel.b)?.scrollIntoView({ block: "nearest", inline: "nearest" });
    show();
  };
  const where = () => {
    const b = box(), Only = [];
    for (let r = b.r0; r <= b.r1; r++) if (!cell(r, b.c0)?.parentNode.hidden) Only.push(r);
    return { Row: b.r0, Col: b.c0, Rows: b.r1 - b.r0 + 1, Cols: b.c1 - b.c0 + 1, ...(Only.length <= b.r1 - b.r0 ? { Only } : {}) };
  };

  document.addEventListener("focusin", e => {
    if (busy) return;
    const td = e.target.closest("td[data-r]");
    if (!td) return;
    if (!many() || !held) { sel = { a: at(td), b: at(td) }; show(); }
    if (!("k" in td.dataset) && (td.dataset.f ?? "") !== td.textContent) td.textContent = td.dataset.f ?? "";
  });
  document.addEventListener("focusout", e => { const td = e.target.closest("td[data-r]"); if (td && !busy) { shut(); commit(td); } });

  // Dragging over cells, Shift and a click, and the headings choose more
  // than one.
  let held = false, fresh = null, pull = null;
  document.addEventListener("pointermove", e => { if (pull) { pull.px = Math.max(24, pull.w + e.clientX - pull.x); pull.moved ||= Math.abs(e.clientX - pull.x) > 2; if (pull.moved) lay(pull); } });
  for (const k of ["pointerup", "pointercancel"]) document.addEventListener(k, () => {
    if (!pull) return;
    const p = pull;
    pull = null;
    delete p.grip.dataset.on;
    if (p.moved) post({ Do: "width", ...p.over, Value: String(narrow(p.px)) });
  });
  document.addEventListener("dblclick", e => { const g = e.target.closest("[data-grip]"); if (g) post({ Do: "width", Col: +g.parentNode.dataset.col }); });
  document.addEventListener("pointerdown", e => {
    const grip = e.target.closest("[data-grip]");
    if (grip && !e.button) {
      e.preventDefault();
      const h = grip.parentNode, k = +h.dataset.col, b = box(), all = b && many() && b.r0 === 0 && b.r1 === size()[0] - 1 && k >= b.c0 && k <= b.c1;
      grip.dataset.on = "";
      pull = { grip, k, x: e.clientX, w: h.getBoundingClientRect().width, over: all ? { Col: b.c0, Cols: b.c1 - b.c0 + 1 } : { Col: k } };
      return;
    }
    const td = e.target.closest("td[data-r]"), head = e.target.closest("[data-col],[data-row]");
    if (e.button || !(td || head)) return;
    if (td) {
      if (e.shiftKey && sel) { e.preventDefault(); extend(at(td)); return; }
      held = e.pointerType === "mouse";
      fresh = td === document.activeElement && !many() ? null : td;
      if (sel) { sel = { a: at(td), b: at(td) }; show(); }
      return;
    }
    const [rows, cols] = size();
    if (head.dataset.col) { const k = +head.dataset.col; sel = { a: [0, e.shiftKey && sel ? sel.a[1] : k], b: [rows - 1, k] }; }
    else { const r = +head.dataset.row; sel = { a: [e.shiftKey && sel ? sel.a[0] : r, 0], b: [r, cols - 1] }; }
    if (document.activeElement?.closest("td[data-r]")) { e.preventDefault(); document.activeElement.blur(); }
    show();
  });
  document.addEventListener("mousedown", e => { if (e.shiftKey && e.target.closest("td[data-r]")) e.preventDefault(); });
  document.addEventListener("pointerover", e => {
    const td = held && sel && e.buttons === 1 && e.target.closest("td[data-r]");
    if (!td) return;
    const [r, k] = at(td);
    if (r === sel.b[0] && k === sel.b[1]) return;
    getSelection().removeAllRanges();
    extend([r, k]);
  });
  document.addEventListener("pointerup", () => { held = false; });
  // The first press on a cell chooses all of it, so that typing replaces it;
  // another one puts the caret in it.
  document.addEventListener("click", e => {
    const td = e.target.closest("td[data-r]");
    if (td && td === fresh && td === document.activeElement && !many() && !("k" in td.dataset)) getSelection().selectAllChildren(td);
    if (td && !many() && !e.shiftKey) {
      if ("k" in td.dataset) tick(td);
      else if (choices(td)) menu?.of === td ? shut() : offer(td);
    }
    fresh = null;
  });

  document.addEventListener("keydown", e => {
    const td = e.target.closest("td[data-r]"), mod = e.ctrlKey || e.metaKey, key = e.key.toLowerCase();
    if (e.target.closest("dialog,input,select")) return;
    if (menu && td === menu.of) {
      const d = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (d) { e.preventDefault(); point(menu.at + d); return; }
      if (e.key === "Enter") { e.preventDefault(); settle(menu.at); return; }
      if (e.key === "Escape") { e.preventDefault(); shut(); return; }
      shut();
    } else if (td && choices(td) && (e.altKey && e.key === "ArrowDown")) { e.preventDefault(); offer(td); return; }
    if (td && "k" in td.dataset && e.key === " " && !mod && !e.shiftKey) { e.preventDefault(); tick(td); return; }
    if (td && "k" in td.dataset && (e.key === "Delete" || e.key === "Backspace")) { e.preventDefault(); if (td.textContent === "☑") tick(td); return; }
    if (mod && key === "z" && !(td && td.textContent !== (td.dataset.f ?? ""))) { e.preventDefault(); e.shiftKey ? redo() : undo(); return; }
    if (mod && key === "y") { e.preventDefault(); redo(); return; }
    if (sel && mod && !e.altKey && "bid".includes(key)) { e.preventDefault(); act({ b: "bold", i: "italic", d: "fill" }[key]); return; }
    if (many() && (e.key === "Delete" || e.key === "Backspace")) { e.preventDefault(); act("clear"); return; }
    if (e.key === "Escape") {
      if (td) { if (!("k" in td.dataset)) td.textContent = td.dataset.f ?? ""; td.blur(); }
      sel = null;
      show();
      return;
    }
    if (!td) return;
    const [r, k] = at(td), d = { ArrowDown: [1, 0], ArrowUp: [-1, 0], ArrowRight: [0, 1], ArrowLeft: [0, -1] }[e.key];
    if (e.key === " " && (mod || e.shiftKey) && whole(td)) {
      e.preventDefault();
      const [rows, cols] = size();
      sel = mod ? { a: [0, k], b: [rows - 1, k] } : { a: [r, 0], b: [r, cols - 1] };
      show();
      return;
    }
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sel = null; cell(r + 1, k) ? go(r + 1, k) : td.blur(); return; }
    if (!d || mod || e.altKey) return;
    if (e.shiftKey) {
      if (!many() && !whole(td)) return;
      e.preventDefault();
      extend([sel.b[0] + d[0], sel.b[1] + d[1]]);
      return;
    }
    if (d[1] && !whole(td)) return;
    e.preventDefault();
    let to = r + d[0];
    while (cell(to, k)?.parentNode.hidden) to += d[0];
    go(to, k + d[1]);
  });

  // Copying takes the formulas along when they are pasted here again.
  const quoted = v => /[\t\n"]/.test(v) ? '"' + v.replace(/"/g, '""') + '"' : v;
  const parse = s => {
    const rows = [[]];
    let v = "", q = false, start = true;
    s = s.replace(/\r\n?/g, "\n").replace(/\n$/, "");
    for (let i = 0; i < s.length; i++) {
      const ch = s[i];
      if (q) { if (ch !== '"') v += ch; else if (s[i + 1] === '"') { v += '"'; i++; } else q = false; }
      else if (ch === '"' && start) { q = true; start = false; }
      else if (ch === "\t" || ch === "\n") { rows.at(-1).push(v); v = ""; start = true; if (ch === "\n") rows.push([]); }
      else { v += ch; start = false; }
    }
    rows.at(-1).push(v);
    return rows;
  };
  const copy = (e, cut) => {
    const td = e.target.closest?.("td[data-r]");
    if (e.target.closest?.("dialog,input") || !sel || !(many() || td && whole(td))) return;
    const b = box(), f = [], v = [];
    for (let r = b.r0; r <= b.r1; r++) {
      if (cell(r, b.c0)?.parentNode.hidden) continue;
      const l = [...Array(b.c1 - b.c0 + 1).keys()].map(k => cell(r, b.c0 + k));
      f.push(l.map(x => x?.dataset.f ?? ""));
      v.push(l.map(x => x && "k" in x.dataset ? x.dataset.f || "FALSE" : x?.dataset.v ?? ""));
    }
    const text = v.map(r => r.map(quoted).join("\t")).join("\n");
    clip = { text, cells: f, from: [b.r0, b.c0] };
    e.clipboardData.setData("text/plain", text);
    e.preventDefault();
    if (cut) act("clear");
    else said.textContent = "Copied";
  };
  document.addEventListener("input", e => {
    const td = e.target.closest("td[data-r]");
    if (td) { const l = trace(td.textContent), h = hint(); if (h && td.textContent.startsWith("=")) h.textContent = uses(l) || hintText; }
  });
  document.addEventListener("copy", e => copy(e));
  document.addEventListener("cut", e => copy(e, true));
  document.addEventListener("paste", e => {
    const td = e.target.closest?.("td[data-r]");
    if (e.target.closest?.("dialog,input") || !sel) return;
    const text = e.clipboardData.getData("text/plain"), own = clip && text.replace(/\r\n?/g, "\n") === clip.text;
    if (!text || td && !many() && (!whole(td) || !own && !/[\t\n]/.test(text))) return;
    e.preventDefault();
    const cells = own ? clip.cells : parse(text), w = where();
    if (td) td.textContent = td.dataset.f ?? "";
    post({ Do: "paste", ...w, Cells: cells, ...(own ? { From: clip.from } : {}) });
    if (!many()) { sel = { a: sel.a, b: [sel.a[0] + cells.length - 1, sel.a[1] + Math.max(...cells.map(r => r.length)) - 1] }; show(); }
  });

  // The used part of the sheet, for what is done to all of it.
  const used = () => {
    let r1 = 0, c1 = 0;
    tables()[now].querySelectorAll("td").forEach(td => { if (td.dataset.f) { r1 = Math.max(r1, +td.dataset.r); c1 = Math.max(c1, +td.dataset.c); } });
    return { r0: 0, c0: 0, r1, c1 };
  };

  const act = async (what, value) => {
    const free = ["undo", "redo", "sheet+", "sheet=", "sheet-", "chart", "pivot", "freeze1", "unfreeze", "ask", "source"];
    if (!sel && !free.includes(what)) { said.textContent = "Choose a cell first"; return; }
    const name = panes[now].querySelector("[data-sheet]").dataset.name, first = sel && cell(box().r0, box().c0);
    const w = sel && where();
    switch (what) {
      case "ask": {
        const b = many() || sel ? box() : used(), rows = [];
        for (let r = b.r0; r <= Math.min(b.r1, b.r0 + 60); r++) if (!cell(r, b.c0)?.parentNode.hidden) rows.push([...Array(b.c1 - b.c0 + 1).keys()].map(k => cell(r, b.c0 + k)).map(x => quoted(x?.dataset.f?.startsWith("=") ? x.dataset.f + " → " + x.dataset.v : x && "k" in x.dataset ? x.dataset.f : x?.dataset.v ?? "")).join("\t"));
        return chat.ask("Cells " + letter(b.c0) + (b.r0 + 1) + ":" + letter(b.c1) + (b.r1 + 1) + " of the sheet “" + name + "”", rows.join("\n"));
      }
      case "source": return refill(source());
      case "history": return history(box().r0, box().c0);
      case "undo": return undo();
      case "redo": return redo();
      case "bold": case "italic": return post({ Do: "style", ...w, Name: what, Value: what[0] in first.dataset ? "no" : "" });
      case "align": if (value.endsWith("wrap")) return post({ Do: "style", ...w, Name: "wrap", Value: value === "wrap" ? "" : "no" }); // falls through
      case "format": case "color": case "border": return post({ Do: "style", ...w, Name: what, Value: value === "auto" ? "General" : value });
      case "paint": return post({ Do: "style", ...w, Name: "fill", Value: value });
      case "rows+": case "rows-": case "cols+": case "cols-": case "clear":
        if (what.endsWith("-")) sel = { a: [w.Row, w.Col], b: [w.Row, w.Col] };
        return post({ Do: what, ...w });
      case "width": {
        const h = tables()[now].querySelector('[data-col="' + w.Col + '"]'), v = await ask("The width of " + (w.Cols > 1 ? "the columns" : "column " + letter(w.Col)) + ", in letters. Empty means as wide as it needs.", [{ label: "Width", name: "width", value: String(Math.round(narrow(h.getBoundingClientRect().width))) }], "Set the width");
        return v && post({ Do: "width", Col: w.Col, Cols: w.Cols, Value: v.width.trim() });
      }
      case "freeze1": return post({ Do: "freeze", Row: 1 });
      case "freeze":
        if (!w.Row && !w.Col) { said.textContent = "Choose the first cell that should scroll"; return; }
        return post({ Do: "freeze", Row: w.Row, Col: w.Col });
      case "unfreeze": return post({ Do: "freeze", Value: "no" });
      case "when": {
        const v = await ask("Colour the cells of " + letter(w.Col) + (w.Row + 1) + ":" + letter(w.Col + w.Cols - 1) + (w.Row + w.Rows) + " that", [
          { label: "Fit", name: "if", options: [[">", "are more than"], ["<", "are less than"], [">=", "are at least"], ["<=", "are at most"], ["=", "are"], ["!=", "are not"], ["~", "have the text"], ["dup", "are there more than once"]] },
          { label: "Number or text", name: "than" },
          { label: "Colour", name: "how", options: [["fill=#FFC7CE color=#9C0006", "Red"], ["fill=#FFEB9C color=#7A4B00", "Yellow"], ["fill=#C6EFCE color=#006100", "Green"], ["fill=#BFD3FF color=#1D3A8A", "Blue"], ["bold", "Bold letters only"]] },
        ], "Colour them");
        return v && post({ Do: "when", ...w, Name: v.if === "dup" ? "dup" : v.if + v.than.trim(), Value: v.how });
      }
      case "scale": {
        const v = await ask("Colour the numbers from the lowest to the highest", [{ label: "Colours", name: "how", options: [["#F8A9A9 #FFEB9C #9ED8AB", "Red, yellow, green"], ["#9ED8AB #FFEB9C #F8A9A9", "Green, yellow, red"], ["#FFFFFF #7FB2F0", "White to blue"], ["#FFFFFF #F5A56B", "White to orange"]] }], "Colour them");
        return v && post({ Do: "scale", ...w, Value: v.how });
      }
      case "list": {
        const td = first, v = await ask("What these cells can be, with commas in between, or the cells that have it, such as =Lists!A1:A9", [{ label: "Choices", name: "list", value: (choices(td) || []).join(", ") }], "Set the choices");
        return v && post({ Do: "list", ...w, Value: v.list });
      }
      case "merge": case "check": case "rule-": case "merge-": return post({ Do: what, ...w });
      case "pivot": {
        const b = many() ? box() : used(), names = [];
        if (b.c1 === b.c0 || b.r1 === b.r0) { said.textContent = "Choose a table with a row of names on top"; return; }
        for (let k = b.c0; k <= b.c1; k++) names.push([String(k - b.c0), cell(b.r0, k)?.dataset.v || "Column " + letter(k)]);
        let num = names.length - 1;
        while (num > 0 && !("n" in (cell(b.r0 + 1, b.c0 + num)?.dataset || {}))) num--;
        const v = await ask("Sum up the table " + letter(b.c0) + (b.r0 + 1) + ":" + letter(b.c1) + (b.r1 + 1) + " in a new sheet", [
          { label: "A row for each", name: "rows", options: names }, { label: "A column for each", name: "cols", options: [["-1", "None"], ...names] },
          { label: "Work out the", name: "how", options: [["sum", "Sum"], ["count", "Count"], ["average", "Average"], ["min", "Lowest"], ["max", "Highest"]] }, { label: "Of", name: "value", options: names, value: String(num) },
        ], "Sum it up");
        if (!v) return;
        const n = panes.length;
        sel = null;
        await post({ Do: "pivot", Row: b.r0, Col: b.c0, Rows: b.r1 - b.r0 + 1, Cols: b.c1 - b.c0 + 1, Pivot: { Rows: +v.rows, Cols: +v.cols, Value: +v.value, How: v.how } });
        if (panes.length > n) pick(n);
        return;
      }
      case "rows+after": return post({ Do: "rows+", ...w, Row: w.Row + w.Rows });
      case "cols+after": return post({ Do: "cols+", ...w, Col: w.Col + w.Cols });
      case "fill": return post(w.Rows > 1 || !w.Row ? { Do: "fill", ...w } : { Do: "fill", ...w, Row: w.Row - 1, Rows: 2 });
      case "sort": return post({ Do: "sort", ...w, Value: value });
      case "sum": {
        const b = box(), one = b.r0 === b.r1;
        const row = one ? b.r0 : b.r1 + 1, put = [];
        for (let k = b.c0; k <= b.c1; k++) {
          let from = b.r0, to = b.r1;
          if (one) { to = row - 1; from = row; while (cell(from - 1, k) && "n" in cell(from - 1, k).dataset) from--; }
          let has = false;
          for (let r = from; r <= to; r++) has ||= "n" in (cell(r, k)?.dataset || {});
          put.push(has ? "=SUM(" + letter(k) + (from + 1) + ":" + letter(k) + (to + 1) + ")" : cell(row, k)?.dataset.f ?? "");
        }
        if (!put.some(v => v.startsWith("=SUM("))) { said.textContent = "There are no numbers above to add up"; return; }
        return post({ Do: "paste", Row: row, Col: b.c0, Cells: [put] });
      }
      case "chart": {
        const b = many() ? box() : used(), range = letter(b.c0) + (b.r0 + 1) + ":" + letter(b.c1) + (b.r1 + 1);
        const v = await ask("A chart of " + range + ". The first column has the names, the first row says what each column is.", [{ label: "Kind", name: "kind", options: [["bar", "Bars"], ["line", "Lines"], ["area", "Areas"], ["pie", "Pie"], ["donut", "Donut"], ["radar", "Radar"]] }, { label: "Title", name: "title" }], "Add the chart");
        if (v) await post({ Do: "chart", Row: b.r0, Col: b.c0, Rows: b.r1 - b.r0 + 1, Cols: b.c1 - b.c0 + 1, Name: v.kind, Value: v.title }), panes[now].querySelector("[data-charts] figure:last-child")?.scrollIntoView({ block: "nearest" });
        return;
      }
      case "sheet+": sel = null; await post({ Do: what }); return pick(panes.length - 1);
      case "sheet=": { const v = await ask("A new name for " + name, [{ label: "Name", name: "name", value: name }], "Rename"); return v?.name.trim() && post({ Do: what, Name: v.name.trim() }); }
      case "sheet-": if (await ask("Delete the sheet " + name + "? Undo brings it back.", [], "Delete")) { sel = null; return post({ Do: what }); }
    }
  };
  tools.addEventListener("click", e => { const b = e.target.closest("button[data-do]"); if (b && !["filter", "find"].includes(b.dataset.do)) act(b.dataset.do); });
  bar.addEventListener("click", async e => {
    const how = e.target.closest("[data-replace]")?.dataset.replace, Name = what.value, Value = bar.querySelector('[name="with"]').value;
    if (!how || !Name) return;
    if (how === "one") {
      if (on < 0) { seek(1); return; }
      const [r, k] = at(hits[on]), had = hits[on];
      await post({ Do: "replace", Row: r, Col: k, Only: [r], Name, Value });
      hits[on] === had ? seek(1) : hits[on]?.scrollIntoView({ block: "center", inline: "nearest" });
      return;
    }
    const n = hits.length;
    await post({ Do: "replace", Name, Value });
    if (said.textContent === "Saved") count.textContent = n + (n === 1 ? " cell changed" : " cells changed");
  });
  tools.addEventListener("change", e => {
    const s = e.target.closest("select[data-do]"), v = s?.value;
    if (!v) return;
    s.value = "";
    if (["cells", "sheets", "rules"].includes(s.dataset.do)) act(v);
    else act(s.dataset.do === "fill" ? "paint" : s.dataset.do, v);
  });
  document.addEventListener("click", e => { const b = e.target.closest("[data-unchart]"); if (b) post({ Do: "chart-", Row: +b.dataset.unchart }); });
})();

// A whiteboard: notes, shapes, areas, arrows and drawn lines on a plane that
// can be moved and zoomed. What is on it is a list of things (chat/board.go);
// this draws it, and tells the server what the owner changed.
(() => {
  const c = CONFIG, box = document.querySelector("[data-board]"), tools = document.querySelector("[data-tools-row]"), said = document.querySelector("[data-said]");
  const NS = "http://www.w3.org/2000/svg";
  const el = (n, a = {}, ...kids) => { const e = document.createElementNS(NS, n); for (const k in a) if (a[k] != null) e.setAttribute(k, a[k]); e.append(...kids); return e; };
  const dark = () => { const s = getComputedStyle(document.documentElement).colorScheme; return s === "dark" || s !== "light" && matchMedia("(prefers-color-scheme: dark)").matches; };
  const paint = { yellow: "#FFE27A", pink: "#FFC2D6", blue: "#BBD7FF", green: "#BFEBC4", orange: "#FFCF9E", purple: "#DCCBFF", grey: "#DDE1E4", white: "#FFFFFF" };
  const pen = { yellow: ["#8A6A00", "#FFE27A"], pink: ["#B3265E", "#FFA9C6"], blue: ["#1D4ED8", "#9DB8FF"], green: ["#1E7A34", "#8FDB9C"], orange: ["#A84E00", "#FFB774"], purple: ["#6B3FC4", "#CDB4FF"], grey: ["#4A555B", "#B4BDB8"], white: ["#1D2327", "#FFFFFF"] };
  const sizes = { note: [170, 120], box: [170, 90], ellipse: [170, 90], diamond: [170, 110], text: [220, 40], area: [440, 320] };
  const names = { note: "Note", box: "Box", ellipse: "Ellipse", diamond: "Diamond", text: "Text", area: "Area", arrow: "Arrow", pen: "Drawn line" };
  let items = JSON.parse(document.getElementById("board").textContent), chosen = new Set(), view = { x: 0, y: 0, k: 1 }, mode = "", busy = false, field = null;
  const get = id => items.find(i => i.id === id);
  const solid = i => i.type !== "arrow" && i.type !== "pen";
  const uid = () => "n" + Math.random().toString(36).slice(2, 9);

  // --- words, cut into lines that fit
  const ruler = document.createElement("canvas").getContext("2d");
  const wrap = (text, width, size, bold) => {
    ruler.font = (bold ? "600 " : "") + size + "px system-ui, sans-serif";
    const out = [];
    for (const line of String(text || "").split("\n")) {
      let now = "";
      for (let word of line.split(" ")) {
        while (ruler.measureText(word).width > width && word.length > 1) {
          let n = word.length;
          while (n > 1 && ruler.measureText(word.slice(0, n)).width > width) n--;
          if (now) { out.push(now); now = ""; }
          out.push(word.slice(0, n));
          word = word.slice(n);
        }
        const next = now ? now + " " + word : word;
        if (now && ruler.measureText(next).width > width) { out.push(now); now = word; } else now = next;
      }
      out.push(now);
    }
    return out;
  };
  const words = (text, w, h, most, bold) => {
    for (let s = most; ; s--) {
      const l = wrap(text, w, s, bold), fits = l.length * s * 1.3 <= h;
      if (fits || s <= 10) { const n = Math.max(1, Math.floor(h / (s * 1.3))); return { s, l: fits ? l : [...l.slice(0, n - 1), l[n - 1].replace(/.?$/, "…")] }; }
    }
  };
  const lines = (t, x, y, anchor, fill, bold) => {
    const e = el("text", { "font-size": t.s, "font-family": "system-ui, sans-serif", "font-weight": bold ? 600 : null, fill, "text-anchor": anchor });
    t.l.forEach((s, i) => e.append(Object.assign(el("tspan", { x, y: Math.round(y + (i + 0.95) * t.s * 1.3) }), { textContent: i < t.l.length - 1 ? s + " " : s })));
    return e;
  };

  // --- things
  const middle = i => [i.x + i.w / 2, i.y + i.h / 2];
  const edge = (i, to) => { // where a line from its middle leaves it
    const [cx, cy] = middle(i), dx = to[0] - cx, dy = to[1] - cy, a = i.w / 2 + 3, b = i.h / 2 + 3;
    if (!dx && !dy) return [cx, cy];
    const k = i.type === "ellipse" ? 1 / Math.hypot(dx / a, dy / b) : i.type === "diamond" ? 1 / (Math.abs(dx) / a + Math.abs(dy) / b) : 1 / Math.max(Math.abs(dx) / a, Math.abs(dy) / b);
    return [cx + dx * k, cy + dy * k];
  };
  const draw = (i, night) => {
    const g = el("g"), ink = night ? "#E8ECEA" : "#1D2327", line = (pen[i.color] || pen.grey)[night ? 1 : 0];
    if (i.type === "arrow") {
      const a = get(i.from), b = get(i.to);
      if (!a || !b) return g;
      const p = edge(a, middle(b)), q = edge(b, middle(a)), t = Math.atan2(q[1] - p[1], q[0] - p[0]), n = v => Math.round(v * 10) / 10;
      const wing = d => [n(q[0] - 12 * Math.cos(t + d)), n(q[1] - 12 * Math.sin(t + d))].join();
      g.append(el("path", { d: `M${n(p[0])},${n(p[1])}L${n(q[0])},${n(q[1])}`, stroke: "transparent", "stroke-width": 16, fill: "none" }),
        el("path", { class: "edge", d: `M${n(p[0])},${n(p[1])}L${n(q[0])},${n(q[1])}M${wing(0.45)}L${n(q[0])},${n(q[1])}L${wing(-0.45)}`, stroke: line, "stroke-width": 2, fill: "none", "stroke-linecap": "round", "stroke-linejoin": "round" }));
      if (i.text) {
        const s = words(i.text, 150, 60, 14), x = (p[0] + q[0]) / 2, y = (p[1] + q[1]) / 2, h = s.l.length * s.s * 1.3;
        ruler.font = s.s + "px system-ui, sans-serif";
        const w = Math.max(...s.l.map(v => ruler.measureText(v).width)) + 10;
        g.append(el("rect", { x: x - w / 2, y: y - h / 2 - 2, width: w, height: h + 4, rx: 4, fill: night ? "#15191C" : "#F6F7F9" }), lines(s, x, y - h / 2, "middle", ink));
      }
      return g;
    }
    if (i.type === "pen") {
      const d = "M" + i.points.map(p => p.join()).join("L");
      g.append(el("path", { d, stroke: "transparent", "stroke-width": 16, fill: "none" }), el("path", { class: "edge", d, stroke: line, "stroke-width": 3, fill: "none", "stroke-linecap": "round", "stroke-linejoin": "round" }));
      return g;
    }
    const { x, y, w, h } = i, [cx, cy] = middle(i);
    if (i.type === "area") {
      g.append(el("rect", { class: "edge", x, y, width: w, height: h, rx: 10, fill: i.color ? paint[i.color] : night ? "#FFFFFF" : "#1D2327", "fill-opacity": i.color ? (night ? 0.14 : 0.3) : 0.04, stroke: line, "stroke-width": 1.5 }), lines(words(i.text, w - 28, 26, 18, true), x + 14, y + 9, "start", ink, true));
      return g;
    }
    if (i.type === "text") {
      g.append(el("rect", { class: "edge", x, y, width: w, height: h, rx: 4, fill: "transparent" }), lines(words(i.text, w - 8, h, 22), x + 4, y, "start", i.color ? line : ink));
      return g;
    }
    const look = { class: "edge", fill: paint[i.color] || (i.type === "note" ? paint.yellow : "#FFFFFF"), stroke: i.type === "note" ? "#00000026" : night ? "#B4BDB8" : "#4A555B", "stroke-width": i.type === "note" ? 1 : 1.5 };
    if (i.type === "ellipse") g.append(el("ellipse", { ...look, cx, cy, rx: w / 2, ry: h / 2 }));
    else if (i.type === "diamond") g.append(el("path", { ...look, d: `M${cx},${y}L${x + w},${cy}L${cx},${y + h}L${x},${cy}Z` }));
    else g.append(el("rect", { ...look, x, y, width: w, height: h, rx: i.type === "note" ? 4 : 8 }));
    const k = i.type === "ellipse" ? 0.72 : i.type === "diamond" ? 0.56 : 1, tw = w * k - 20, th = h * k - 16, t = words(i.text, tw, th, 16), tall = t.l.length * t.s * 1.3;
    g.append(lines(t, cx, cy - tall / 2, "middle", "#1D2327"));
    return g;
  };
  const order = () => ["area", "arrow", "", "pen"].flatMap(k => items.filter(i => k ? i.type === k : solid(i) && i.type !== "area"));
  const label = i => {
    const t = n => { const v = get(n); return (v?.text || names[v?.type] || "").slice(0, 60); };
    return i.type === "arrow" ? "Arrow from " + t(i.from) + " to " + t(i.to) + (i.text ? ": " + i.text : "") : names[i.type] + (i.text ? ": " + i.text : "") + (i.in && get(i.in) ? ", in " + t(i.in) : "");
  };

  const svg = el("svg", { role: "group", "aria-label": c.title + ", a whiteboard", tabindex: 0 }), world = el("g"), top = el("g");
  const empty = document.createElement("p");
  empty.dataset.empty = "";
  empty.textContent = c.owner ? "Nothing here yet. Double-click to add a note, or paste a list." : "Nothing here yet.";
  box.append(svg, empty);
  svg.append(world, top);
  const nodes = new Map();
  const node = i => {
    const g = draw(i, dark());
    g.dataset.id = i.id;
    g.setAttribute("tabindex", c.owner ? 0 : -1);
    g.setAttribute("role", c.owner ? "button" : "img");
    g.setAttribute("aria-label", label(i));
    if (c.owner) { g.toggleAttribute("data-on", chosen.has(i.id)); g.setAttribute("aria-pressed", chosen.has(i.id)); }
    return g;
  };
  const render = () => {
    const focus = document.activeElement?.closest?.("[data-id]")?.dataset.id;
    nodes.clear();
    world.replaceChildren(...order().map(i => { const g = node(i); nodes.set(i.id, g); return g; }));
    empty.hidden = !!items.length;
    marks();
    if (focus && nodes.has(focus)) nodes.get(focus).focus({ preventScroll: true });
  };
  const redraw = ids => { // these, and the arrows that touch them
    for (const i of items) if (ids.has(i.id) || i.type === "arrow" && (ids.has(i.from) || ids.has(i.to))) {
      const old = nodes.get(i.id), g = node(i), had = old === document.activeElement;
      old.replaceWith(g);
      nodes.set(i.id, g);
      if (had) g.focus({ preventScroll: true });
    }
    marks();
  };
  const marks = () => { // what the one that is chosen can be pulled by
    const i = chosen.size === 1 && get([...chosen][0]), s = 1 / view.k;
    top.replaceChildren();
    if (c.owner && i && solid(i)) top.append(el("rect", { class: "grip", x: i.x + i.w - 7 * s, y: i.y + i.h - 7 * s, width: 14 * s, height: 14 * s, rx: 3 * s }), el("circle", { class: "link", cx: i.x + i.w + 16 * s, cy: i.y + i.h / 2, r: 8 * s }));
    const b = d => tools.querySelector(`[data-do="${d}"]`);
    if (!c.owner) return;
    b("edit").disabled = !(chosen.size === 1 && i && i.type !== "pen");
    b("copy").disabled = b("delete").disabled = b("ask").disabled = !chosen.size;
    b("ask").hidden = !chat.can;
    b("pen").setAttribute("aria-pressed", mode === "pen");
    b("link").setAttribute("aria-pressed", mode === "link");
    box.dataset.mode = mode;
  };

  // --- where one looks
  const look = () => {
    const t = `translate(${view.x} ${view.y}) scale(${view.k})`;
    world.setAttribute("transform", t);
    top.setAttribute("transform", t);
    document.querySelector("[data-zoom]").textContent = Math.round(view.k * 100) + "%";
    marks();
  };
  const spot = e => { const r = svg.getBoundingClientRect(); return [(e.clientX - r.left - view.x) / view.k, (e.clientY - r.top - view.y) / view.k]; };
  const zoom = (k, x = svg.clientWidth / 2, y = svg.clientHeight / 2) => {
    k = Math.max(0.05, Math.min(4, k));
    view = { k, x: x - (x - view.x) * k / view.k, y: y - (y - view.y) * k / view.k };
    look();
  };
  const bounds = l => {
    let a = Infinity, b = Infinity, d = -Infinity, e = -Infinity;
    for (const i of l) for (const [x, y] of i.type === "pen" ? i.points : solid(i) ? [[i.x, i.y], [i.x + i.w, i.y + i.h]] : []) { a = Math.min(a, x); b = Math.min(b, y); d = Math.max(d, x); e = Math.max(e, y); }
    return a === Infinity ? null : [a, b, d - a, e - b];
  };
  const all = () => {
    const b = bounds(items), w = svg.clientWidth, h = svg.clientHeight;
    if (!b || !w) { view = { x: w / 2 || 0, y: h / 2 || 0, k: 1 }; return look(); }
    const k = Math.max(0.05, Math.min(1.2, (w - 48) / b[2], (h - 48) / b[3]));
    view = { k, x: (w - b[2] * k) / 2 - b[0] * k, y: (h - b[3] * k) / 2 - b[1] * k };
    look();
  };
  let touched = false;
  new ResizeObserver(() => { if (!touched) all(); }).observe(box);

  // --- saving it as a picture
  const picture = () => {
    const b = bounds(items) || [0, 0, 400, 300], m = 24, out = el("svg", { xmlns: NS, width: Math.ceil(b[2] + 2 * m), height: Math.ceil(b[3] + 2 * m), viewBox: [b[0] - m, b[1] - m, b[2] + 2 * m, b[3] + 2 * m].map(Math.round).join(" ") });
    out.append(el("rect", { x: b[0] - m, y: b[1] - m, width: "100%", height: "100%", fill: "#F6F7F9" }), ...order().map(i => draw(i, false)));
    return new XMLSerializer().serializeToString(out);
  };
  const give = (blob, ext) => { const a = document.createElement("a"); a.href = URL.createObjectURL(blob); a.download = c.title + ext; a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 20000); };
  const png = () => new Promise((yes, no) => {
    const im = new Image(), url = URL.createObjectURL(new Blob([picture()], { type: "image/svg+xml" }));
    im.onload = () => {
      const k = Math.min(2, 8000 / Math.max(im.width, im.height)), v = document.createElement("canvas");
      v.width = im.width * k;
      v.height = im.height * k;
      v.getContext("2d").drawImage(im, 0, 0, v.width, v.height);
      URL.revokeObjectURL(url);
      v.toBlob(b => b ? yes(b) : no(), "image/png");
    };
    im.onerror = no;
    im.src = url;
  });
  chat.picture = async () => { const f = new FileReader(), b = await png(); return new Promise(yes => { f.onload = () => yes(f.result); f.readAsDataURL(b); }); };
  const acts = {
    in: () => { touched = true; zoom(view.k * 1.25); }, out: () => { touched = true; zoom(view.k / 1.25); }, fit: all,
    save: async v => {
      if (v === "svg") return give(new Blob([picture()], { type: "image/svg+xml" }), ".svg");
      try { give(await png(), ".png"); } catch { said.textContent = "The picture couldn't be made"; }
    },
  };
  svg.addEventListener("wheel", e => {
    e.preventDefault();
    touched = true;
    const r = svg.getBoundingClientRect();
    if (e.ctrlKey || e.metaKey) zoom(view.k * Math.exp(-e.deltaY * (e.deltaMode ? 0.05 : 0.004)), e.clientX - r.left, e.clientY - r.top);
    else { const k = e.deltaMode ? 24 : 1; view.x -= (e.shiftKey ? e.deltaY : e.deltaX) * k; view.y -= (e.shiftKey ? 0 : e.deltaY) * k; look(); }
  }, { passive: false });

  // --- changing it
  const ed = c.owner && editor("/canvas/" + c.id + "/board", tools, v => {
    if (busy || field || ed.waiting()) return false; // the owner is ahead of this
    const now = JSON.parse(v);
    if (JSON.stringify(now) === JSON.stringify(items)) return;
    items = now;
    chosen = new Set([...chosen].filter(get));
    render();
  }, c.at, c.text);
  const put = (l, gone = []) => { if (l.length || gone.length) ed.post({ Items: l.map(i => structuredClone(i)), Gone: gone }); };
  const choose = (ids, more) => {
    const was = chosen;
    chosen = new Set(more ? [...chosen, ...ids] : ids);
    if (more && ids.length === 1 && was.has(ids[0])) chosen.delete(ids[0]);
    for (const id of new Set([...was, ...chosen])) { const g = nodes.get(id); g?.toggleAttribute("data-on", chosen.has(id)); g?.setAttribute("aria-pressed", chosen.has(id)); }
    marks();
  };
  // home finds the area that a thing lies in.
  const home = i => {
    if (!solid(i) || i.type === "area") return false;
    const [x, y] = middle(i), a = items.filter(v => v.type === "area" && x > v.x && x < v.x + v.w && y > v.y && y < v.y + v.h).sort((p, q) => p.w * p.h - q.w * q.h)[0], was = i.in || "";
    if (a) i.in = a.id; else delete i.in;
    return was !== (i.in || "");
  };
  // room is the free place that is nearest to where a new thing would go.
  const room = i => {
    const l = items.filter(o => solid(o) && (o.type !== "area" || i.type === "area")), free = (x, y) => !l.some(o => x < o.x + o.w + 10 && o.x < x + i.w + 10 && y < o.y + o.h + 10 && o.y < y + i.h + 10);
    let best = null;
    for (let n = 0; n < 14 && !best; n++) for (let a = -n; a <= n; a++) for (let b = -n; b <= n; b++) {
      if (Math.max(Math.abs(a), Math.abs(b)) !== n) continue;
      const x = i.x + a * (i.w + 20) / 2, y = i.y + b * (i.h + 20) / 2, d = Math.hypot(a * i.w, b * i.h * 1.6);
      if (free(x, y) && (!best || d < best[2])) best = [Math.round(x), Math.round(y), d];
    }
    return best || [i.x, i.y];
  };
  const add = (type, at, more = {}) => {
    const [w, h] = sizes[type], p = at || [(svg.clientWidth / 2 - view.x) / view.k, (svg.clientHeight / 2 - view.y) / view.k];
    const i = { id: uid(), type, x: Math.round(p[0] - w / 2), y: Math.round(p[1] - h / 2), w, h, ...more };
    if (!at) [i.x, i.y] = room(i);
    home(i);
    items.push(i);
    return i;
  };
  const join = (from, to) => {
    if (from === to || items.some(i => i.type === "arrow" && i.from === from && i.to === to)) return;
    const i = { id: uid(), type: "arrow", from, to };
    items.push(i);
    render();
    choose([i.id]);
    put([i]);
  };
  const drop = () => {
    const gone = new Set(chosen);
    for (const i of items) if (i.type === "arrow" && (gone.has(i.from) || gone.has(i.to))) gone.add(i.id);
    const free = items.filter(i => i.in && gone.has(i.in) && !gone.has(i.id));
    free.forEach(i => { delete i.in; });
    items = items.filter(i => !gone.has(i.id));
    chosen = new Set();
    render();
    svg.focus();
    put(free, [...gone]);
  };
  const twin = (l, d = 24) => {
    const ids = new Map(l.map(i => [i.id, uid()]));
    const out = l.filter(i => i.type !== "arrow" || ids.has(i.from) && ids.has(i.to)).map(i => {
      const n = { ...structuredClone(i), id: ids.get(i.id) };
      if (solid(n)) { n.x += d; n.y += d; }
      if (n.points) n.points = n.points.map(([x, y]) => [x + d, y + d]);
      if (n.type === "arrow") { n.from = ids.get(n.from); n.to = ids.get(n.to); }
      if (n.in) n.in = ids.get(n.in) || n.in;
      return n;
    });
    items.push(...out);
    render();
    choose(out.map(i => i.id));
    put(out);
  };
  const write = i => { // its words, in a field over it
    field?.blur();
    const t = field = document.createElement("textarea"), mid = i.type === "arrow" ? (a => b => [(middle(a)[0] + middle(b)[0]) / 2 - 80, (middle(a)[1] + middle(b)[1]) / 2 - 32])(get(i.from))(get(i.to)) : [i.x, i.y];
    t.value = i.text || "";
    t.setAttribute("aria-label", "Text of the " + names[i.type].toLowerCase());
    Object.assign(t.style, { left: Math.max(4, mid[0] * view.k + view.x) + "px", top: Math.max(4, mid[1] * view.k + view.y) + "px", width: Math.max(150, (i.w || 160) * view.k) + "px", height: Math.max(64, i.type === "area" ? 64 : (i.h || 64) * view.k) + "px" });
    let done = false;
    const end = keep => {
      if (done) return;
      done = true;
      field = null;
      const v = t.value.trim(), here = document.activeElement === t;
      t.remove();
      if (keep && v !== (i.text || "")) {
        if (v) i.text = v; else delete i.text;
        redraw(new Set([i.id]));
        put([i]);
      } else if (i.fresh) put([i]);
      delete i.fresh;
      if (here) nodes.get(i.id)?.focus({ preventScroll: true });
    };
    t.onblur = () => end(true);
    t.onkeydown = e => { e.stopPropagation(); if (e.key === "Escape") end(false); else if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); end(true); } };
    box.append(t);
    t.focus();
    t.select();
  };

  // --- pointers: one moves, pulls or draws; two zoom
  const down = new Map();
  let act = null;
  svg.addEventListener("pointerdown", e => {
    if (e.button > 1) return;
    field?.blur();
    svg.setPointerCapture(e.pointerId);
    down.set(e.pointerId, [e.clientX, e.clientY]);
    if (down.size === 2) { act?.stop?.(); act = null; far = null; busy = false; return; } // two fingers move the board, not what is on it
    if (down.size > 2) return;
    const g = e.target.closest?.("[data-id]"), id = g?.dataset.id, from = spot(e), now = [e.clientX, e.clientY];
    const pan = () => { const v = { ...view }; act = { move: p => { touched = true; view.x = v.x + p.clientX - now[0]; view.y = v.y + p.clientY - now[1]; look(); } }; };
    if (!c.owner || e.button === 1) return pan();
    if (mode === "pen") {
      const points = [from.map(Math.round)], line = el("path", { fill: "none", stroke: dark() ? "#E8ECEA" : "#1D2327", "stroke-width": 3, "stroke-linecap": "round", "stroke-linejoin": "round" });
      world.append(line);
      busy = true;
      act = {
        move: p => { const q = spot(p).map(Math.round), l = points.at(-1); if (Math.hypot(q[0] - l[0], q[1] - l[1]) * view.k > 2.5 && points.length < 4000) { points.push(q); line.setAttribute("d", "M" + points.map(v => v.join()).join("L")); } },
        stop: () => line.remove(),
        end: () => { line.remove(); if (points.length < 2) return; const i = { id: uid(), type: "pen", points }; items.push(i); render(); put([i]); },
      };
      return;
    }
    if (e.target.classList.contains("grip")) {
      const i = get([...chosen][0]), { w, h } = i;
      busy = true;
      act = { move: p => { const q = spot(p); i.w = Math.max(40, Math.round(w + q[0] - from[0])); i.h = Math.max(30, Math.round(h + q[1] - from[1])); redraw(new Set([i.id])); }, stop: () => { i.w = w; i.h = h; redraw(new Set([i.id])); }, end: moved => moved && put([i]) };
      return;
    }
    if (e.target.classList.contains("link") || mode === "link" && id && solid(get(id))) {
      const i = get(e.target.classList.contains("link") ? [...chosen][0] : id), line = el("path", { fill: "none", stroke: "currentColor", "stroke-width": 2, "stroke-dasharray": "6 5", "pointer-events": "none" });
      if (mode === "link" && chosen.size === 1 && !chosen.has(id) && solid(get([...chosen][0]))) { act = { move() {}, end: () => { const a = [...chosen][0]; mode = ""; join(a, id); } }; return; }
      if (mode === "link") choose([i.id]);
      top.append(line);
      busy = true;
      const under = p => [...items].reverse().filter(v => solid(v) && v !== i).sort((a, b) => (a.type === "area") - (b.type === "area")).find(v => { const q = spot(p); return q[0] > v.x && q[0] < v.x + v.w && q[1] > v.y && q[1] < v.y + v.h; });
      act = { move: p => { const q = spot(p); line.setAttribute("d", `M${edge(i, q)}L${q}`); }, stop: () => line.remove(), end: (moved, p) => { line.remove(); const o = moved && under(p); if (o) { mode = ""; join(i.id, o.id); } } };
      return;
    }
    if (!id) {
      if (!e.shiftKey) { choose([]); return pan(); }
      const r = document.createElement("div"), b = svg.getBoundingClientRect();
      r.dataset.marquee = "";
      box.append(r);
      act = {
        move: p => Object.assign(r.style, { left: Math.min(now[0], p.clientX) - b.left + "px", top: Math.min(now[1], p.clientY) - b.top + "px", width: Math.abs(p.clientX - now[0]) + "px", height: Math.abs(p.clientY - now[1]) + "px" }),
        stop: () => r.remove(),
        end: (moved, p) => { r.remove(); const q = spot(p), [x1, x2] = [from[0], q[0]].sort((a, b) => a - b), [y1, y2] = [from[1], q[1]].sort((a, b) => a - b); choose(items.filter(i => { const o = i.type === "arrow" ? null : bounds([i]); return o && o[0] >= x1 && o[1] >= y1 && o[0] + o[2] <= x2 && o[1] + o[3] <= y2; }).map(i => i.id), true); },
      };
      return;
    }
    g.focus({ preventScroll: true });
    if (e.shiftKey) { choose([id], true); act = null; return; }
    if (!chosen.has(id)) choose([id]);
    const l = moving(), old = l.map(i => [i.x, i.y, i.points]);
    busy = true;
    act = {
      move: p => { const q = spot(p); shift(l, old, q[0] - from[0], q[1] - from[1]); },
      stop: () => shift(l, old, 0, 0),
      end: moved => { if (moved) settle(l); else choose([id]); },
    };
  });
  // moving is what goes along: an area takes what is in it.
  const moving = () => items.filter(i => i.type !== "arrow" && (chosen.has(i.id) || i.in && chosen.has(i.in)));
  const shift = (l, old, dx, dy) => {
    dx = Math.round(dx);
    dy = Math.round(dy);
    l.forEach((i, n) => { if (i.points) i.points = old[n][2].map(([x, y]) => [x + dx, y + dy]); else { i.x = old[n][0] + dx; i.y = old[n][1] + dy; } });
    redraw(new Set(l.map(i => i.id)));
  };
  const settle = l => {
    const ids = new Set(l.map(i => i.id));
    l.forEach(i => { if (!(i.in && ids.has(i.in))) home(i); });
    redraw(ids);
    put(l);
  };
  let far = null;
  svg.addEventListener("pointermove", e => {
    if (!down.has(e.pointerId)) return;
    const start = down.get(e.pointerId);
    if (down.size === 2) {
      const [a, b] = [...down.values()], d = Math.hypot(a[0] - b[0], a[1] - b[1]);
      down.set(e.pointerId, [e.clientX, e.clientY]);
      const [p, q] = [...down.values()], r = svg.getBoundingClientRect(), n = Math.hypot(p[0] - q[0], p[1] - q[1]);
      touched = true;
      view.x += (p[0] + q[0] - a[0] - b[0]) / 2;
      view.y += (p[1] + q[1] - a[1] - b[1]) / 2;
      zoom(view.k * n / (d || 1), (p[0] + q[0]) / 2 - r.left, (p[1] + q[1]) / 2 - r.top);
      return;
    }
    if (!act) return;
    if (!far && Math.hypot(e.clientX - start[0], e.clientY - start[1]) < 4 && mode !== "pen") return;
    far = true;
    act.move(e);
  });
  const up = e => {
    if (!down.delete(e.pointerId)) return;
    const a = act, m = !!far;
    act = null;
    far = null;
    busy = false;
    if (e.type === "pointercancel") a?.stop?.();
    else a?.end?.(m, e);
    marks();
  };
  svg.addEventListener("pointerup", up);
  svg.addEventListener("pointercancel", up);

  render();
  all();
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", render);
  if (c.owner) {
    const fresh = (type, at, more) => { const i = add(type, at, more); i.fresh = true; render(); choose([i.id]); write(i); };
    svg.addEventListener("dblclick", e => { if (mode) return; const id = document.elementFromPoint(e.clientX, e.clientY)?.closest("[data-id]")?.dataset.id, /* the pointer is held by the whole board */ i = get(id); if (!i) fresh("note", spot(e)); else if (i.type !== "pen") write(i); });
    svg.addEventListener("focusin", e => { const id = e.target.dataset?.id; if (id && !down.size && !chosen.has(id) && !field && e.target.matches(":focus-visible")) choose([id]); });
    let later = 0, moved = null;
    const keep = () => { clearTimeout(later); if (moved) { const l = moved; moved = null; settle(l); } };
    svg.addEventListener("keydown", e => {
      const ctrl = e.ctrlKey || e.metaKey, k = e.key, d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[k];
      if (d && !ctrl) {
        const n = e.shiftKey ? 1 : 10, l = moving();
        if (l.length) { moved = l; shift(l, l.map(i => [i.x, i.y, i.points]), d[0] * n, d[1] * n); clearTimeout(later); later = setTimeout(keep, 600); }
        else { touched = true; view.x -= d[0] * 60; view.y -= d[1] * 60; look(); }
      } else if ((k === "Enter" || k === "F2") && chosen.size === 1 && get([...chosen][0]).type !== "pen") write(get([...chosen][0]));
      else if ((k === "Delete" || k === "Backspace") && chosen.size) { keep(); drop(); }
      else if (k === "Escape") { mode = ""; choose([]); }
      else if (ctrl && k === "a") choose(items.map(i => i.id));
      else if (ctrl && k === "d") { if (chosen.size) twin(items.filter(i => chosen.has(i.id))); }
      else if (ctrl && k.toLowerCase() === "z") { keep(); e.shiftKey ? ed.redo() : ed.undo(); }
      else if (ctrl && k === "y") { keep(); ed.redo(); }
      else if (!ctrl && (k === "+" || k === "=")) acts.in();
      else if (!ctrl && k === "-") acts.out();
      else if (!ctrl && k === "0") all();
      else return;
      e.preventDefault();
    });
    addEventListener("pagehide", keep, true);
    // A copy keeps the things for a board, and their words for elsewhere.
    addEventListener("copy", e => {
      if (field || !chosen.size) return;
      const l = items.filter(i => chosen.has(i.id));
      e.clipboardData.setData("text/plain", l.filter(i => i.text).map(i => i.text).join("\n"));
      e.clipboardData.setData("application/x-board", JSON.stringify(l));
      e.preventDefault();
    });
    addEventListener("paste", e => {
      if (field || e.target.closest?.("input,textarea")) return;
      const own = e.clipboardData.getData("application/x-board"), text = e.clipboardData.getData("text/plain").split("\n").map(s => s.replace(/^\s*(?:[-*•]|\d+[.)])\s+/, "").trim()).filter(Boolean).slice(0, 60);
      if (own) { try { twin(JSON.parse(own), 40); } catch {} }
      else if (text.length) {
        const l = text.map(t => add("note", null, { text: t }));
        render();
        choose(l.map(i => i.id));
        put(l);
      } else return;
      e.preventDefault();
    });
    Object.assign(acts, {
      add: v => fresh(v), ask: () => { const l = items.filter(i => chosen.has(i.id)); chat.ask(l.length === 1 ? (names[l[0].type] || "A thing") + " on the board" : l.length + " things on the board", l.map(({ points, ...i }) => JSON.stringify(i)).join("\n")); }, undo: () => { keep(); ed.undo(); }, redo: () => { keep(); ed.redo(); }, delete: drop,
      edit: () => write(get([...chosen][0])), copy: () => twin(items.filter(i => chosen.has(i.id))),
      pen: () => { mode = mode === "pen" ? "" : "pen"; choose([]); },
      link: () => { const l = [...chosen].filter(id => solid(get(id))); if (l.length === 2) return join(l[0], l[1]); mode = mode === "link" ? "" : "link"; said.textContent = mode ? "Choose two things to connect" : ""; marks(); },
      color: v => { const l = items.filter(i => chosen.has(i.id)); if (!l.length) { said.textContent = "Choose something first"; return; } l.forEach(i => { i.color = v; }); redraw(new Set(chosen)); put(l); },
    });
  }
  tools.addEventListener("click", e => { const b = e.target.closest("button[data-do]"); if (b) acts[b.dataset.do]?.(); });
  tools.addEventListener("change", e => { const s = e.target.closest("select[data-do]"), v = s?.value; if (!s) return; s.value = "?"; if (v !== "?") acts[s.dataset.do](v); });
})();

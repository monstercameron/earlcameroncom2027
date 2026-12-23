// A part for a 3D printer: shows it, measures it, cuts it open and saves it.
// A page calls glimmerPart("#where", {src: "chatfile:bracket.stl"}), or with
// make(values), which returns a geometry, a mesh or a group, and controls for
// its values: [{name, label, min, max, step, value}]. Lengths are in mm, and
// z is up.
window.glimmerPart = async (where, o = {}) => {
  const T = THREE, box = typeof where === "string" ? document.querySelector(where) : where || document.body;
  const el = (tag, set = {}, ...kids) => { const x = Object.assign(document.createElement(tag), set); x.append(...kids); return x; };
  const mm = n => (Math.abs(n) < 0.005 ? 0 : n).toLocaleString("en-US", { maximumFractionDigits: 2 }), unit = o.unit || "mm";
  const title = o.name || document.title || "Part";
  if (!document.querySelector("style[data-part]")) {
    const css = el("style", { textContent: `:where(html:has([data-part-box])){color-scheme:light dark;background:light-dark(#F4F6F5,#171B1E)}[data-part-box]{--pl:light-dark(#8A9599,#6B777C);--pf:light-dark(#1D2327,#E8ECEA);color-scheme:light dark;color:var(--pf);background:light-dark(#F4F6F5,#171B1E);font:16px/1.45 Georgia,serif;display:grid;grid-template-rows:auto minmax(16rem,1fr) auto;min-height:min(100vh,44rem);box-sizing:border-box}[data-part-box] *{box-sizing:border-box}[data-part-row]{display:flex;flex-wrap:wrap;gap:.4rem .6rem;align-items:center;padding:.6rem .8rem}[data-part-row] button,[data-part-row] select{font:inherit;color:inherit;background:none;border:1px solid var(--pl);border-radius:6px;min-height:2.1rem;padding:.2rem .7rem;cursor:pointer}[data-part-row] option{background:light-dark(#fff,#171B1E)}[data-part-row] button[aria-pressed=true]{background:var(--pf);color:light-dark(#fff,#111)}[data-part-row] :focus-visible,[data-part-view]:focus-visible{outline:2px solid light-dark(#1F4BB8,#8FA9F0);outline-offset:2px}[data-part-view]{position:relative;min-width:0;overflow:hidden;touch-action:none}[data-part-view] canvas{display:block;position:absolute;inset:0}[data-part-facts]{padding:.6rem .8rem;margin:0}[data-part-row] label{display:inline-flex;gap:.45rem;align-items:center}[data-part-row] input[type=range]{width:9rem}[data-part-row] output{min-width:3.5rem;font-variant-numeric:tabular-nums}` });
    css.dataset.part = "";
    document.head.append(css);
  }
  const top = el("div"), set = el("div"), view = el("div", { tabIndex: 0 }), foot = el("p"), root = el("div", {}, top, view, el("div", {}, set, foot));
  root.dataset.partBox = "";
  for (const r of [top, set]) r.dataset.partRow = "";
  top.setAttribute("role", "toolbar");
  top.setAttribute("aria-label", "The part");
  view.dataset.partView = "";
  view.setAttribute("role", "img");
  foot.dataset.partFacts = "";
  foot.setAttribute("role", "status");
  set.hidden = !o.controls?.length;
  box.append(root);

  // --- what it is made of
  // flat is any of three's things as the corners of its triangles.
  const flat = thing => {
    if (thing.isBufferGeometry) { const g = thing.index ? thing.toNonIndexed() : thing; return Float32Array.from(g.attributes.position.array); }
    const out = [];
    thing.updateMatrixWorld(true);
    thing.traverse(m => {
      if (!m.isMesh) return;
      const g = m.geometry.clone().applyMatrix4(m.matrixWorld), p = (g.index ? g.toNonIndexed() : g).attributes.position.array;
      for (const v of p) out.push(v);
    });
    return new Float32Array(out);
  };
  const read = async src => {
    const r = await fetch(src), b = await r.arrayBuffer(), text = new TextDecoder().decode(b.slice(0, 2000));
    if (/^\s*(#|o |v |g |mtllib)/m.test(text) && !/^\s*solid/.test(text) && /^\s*v\s/m.test(new TextDecoder().decode(b.slice(0, 200000)))) return new T.OBJLoader().parse(new TextDecoder().decode(b));
    return new T.STLLoader().parse(b);
  };
  let corners = new Float32Array(0), facts = {};
  const weigh = () => {
    const p = corners, lo = [Infinity, Infinity, Infinity], hi = [-Infinity, -Infinity, -Infinity], seen = new Map(), edges = new Map();
    let vol = 0, area = 0;
    const id = i => { const k = Math.round(p[i] * 1e4) + "," + Math.round(p[i + 1] * 1e4) + "," + Math.round(p[i + 2] * 1e4); let n = seen.get(k); if (n === undefined) seen.set(k, n = seen.size); return n; };
    const count = p.length / 9, check = count <= 400000;
    for (let i = 0; i < p.length; i += 9) {
      const [ax, ay, az, bx, by, bz, cx, cy, cz] = p.subarray(i, i + 9);
      for (let k = 0; k < 9; k++) { lo[k % 3] = Math.min(lo[k % 3], p[i + k]); hi[k % 3] = Math.max(hi[k % 3], p[i + k]); }
      const ux = bx - ax, uy = by - ay, uz = bz - az, vx = cx - ax, vy = cy - ay, vz = cz - az, nx = uy * vz - uz * vy, ny = uz * vx - ux * vz, nz = ux * vy - uy * vx;
      area += Math.hypot(nx, ny, nz) / 2;
      vol += (ax * nx + ay * ny + az * nz) / 6;
      if (!check) continue;
      const t = [id(i), id(i + 3), id(i + 6)];
      if (t[0] === t[1] || t[1] === t[2] || t[0] === t[2]) continue;
      for (let k = 0; k < 3; k++) { const a = t[k], b = t[(k + 1) % 3], key = a < b ? a * 2 ** 26 + b : b * 2 ** 26 + a; edges.set(key, (edges.get(key) || 0) + (a < b ? 1 : -1)); }
    }
    facts = { lo, hi, size: count ? hi.map((h, k) => h - lo[k]) : [0, 0, 0], vol: Math.abs(vol), area, count, holes: check ? [...edges.values()].filter(n => n).length : -1 };
  };
  const say = more => {
    const f = facts;
    foot.textContent = (more ? more + " " : "") + `${f.size.map(mm).join(" × ")} ${unit}. ${mm(f.vol / 1000)} cm³, surface ${mm(f.area / 100)} cm², ${f.count.toLocaleString("en-US")} triangles.` + (f.holes > 0 ? ` It isn't closed (${f.holes.toLocaleString("en-US")} open edges), so a slicer may have to mend it.` : f.holes === 0 && f.count ? " It is closed, as a slicer wants it." : "");
    view.setAttribute("aria-label", title + ", " + foot.textContent);
  };

  // --- looking at it
  const dark = matchMedia("(prefers-color-scheme: dark)"), night = () => { const s = getComputedStyle(document.documentElement).colorScheme; return s === "dark" || s !== "light" && dark.matches; };
  const draw = new T.WebGLRenderer({ antialias: true, alpha: true, preserveDrawingBuffer: true }), scene = new T.Scene(), eye = new T.PerspectiveCamera(35, 1, 0.1, 1e5), turn = new T.OrbitControls(eye, draw.domElement);
  draw.localClippingEnabled = true;
  draw.setPixelRatio(Math.min(devicePixelRatio, 2));
  view.append(draw.domElement);
  eye.up.set(0, 0, 1);
  turn.enableDamping = false;
  if (turn.listenToKeyEvents) turn.listenToKeyEvents(view);
  const lamp = new T.DirectionalLight(0xffffff, 2.2);
  scene.add(new T.HemisphereLight(0xffffff, 0x667077, 1.6), lamp);
  const cut = new T.Plane(new T.Vector3(-1, 0, 0), 0), skin = new T.MeshStandardMaterial({ color: o.color || 0x2f5bea, roughness: 0.55, metalness: 0.05, flatShading: true }), inside = new T.MeshBasicMaterial({ color: 0xffc857, side: T.BackSide });
  const body = new T.Group(), marks = new T.Group();
  let grid = null, fitted = 0;
  scene.add(body, marks);
  const render = () => { lamp.position.copy(eye.position); draw.render(scene, eye); };
  turn.addEventListener("change", render);
  const span = () => Math.max(...facts.size, 1);
  const middle = () => new T.Vector3(...facts.lo.map((l, k) => (l + facts.hi[k]) / 2));
  const look = (x, y, z) => {
    const m = facts.count ? middle() : new T.Vector3(), d = Math.hypot(...facts.size) * 1.9 / Math.min(1, eye.aspect) || 100;
    eye.position.copy(m).add(new T.Vector3(x, y, z).normalize().multiplyScalar(d));
    eye.near = d / 100;
    eye.far = d * 20;
    eye.updateProjectionMatrix();
    turn.target.copy(m);
    turn.update();
    render();
  };
  const put = (thing, first) => {
    corners = thing instanceof Float32Array ? thing : flat(thing);
    weigh();
    const g = new T.BufferGeometry();
    g.setAttribute("position", new T.BufferAttribute(corners, 3));
    g.computeVertexNormals();
    body.children.forEach(m => m.geometry.dispose());
    body.clear();
    body.add(new T.Mesh(g, skin), new T.Mesh(g, inside));
    if (grid) scene.remove(grid);
    const step = 10 ** Math.max(0, Math.ceil(Math.log10(span())) - 1), wide = Math.ceil(span() * 1.6 / step / 2) * 2 * step;
    grid = new T.GridHelper(wide, wide / step, night() ? 0x6b777c : 0x8a9599, night() ? 0x333b40 : 0xd5dbd8);
    grid.rotation.x = Math.PI / 2;
    if (facts.count) grid.position.set((facts.lo[0] + facts.hi[0]) / 2, (facts.lo[1] + facts.hi[1]) / 2, facts.lo[2]);
    scene.add(grid);
    unmark();
    slice();
    const big = Math.hypot(...facts.size);
    if (first) { look(1, -1.3, 0.8); fitted = big; }
    else if (big && (big > fitted * 1.1 || big < fitted / 2)) { // the same way, from as far as it takes
      const way = eye.position.clone().sub(turn.target);
      look(way.x, way.y, way.z);
      fitted = big;
    }
    render();
    say();
  };

  // --- tools
  const button = (label, fn, press) => { const b = el("button", { type: "button", textContent: label, onclick: () => fn(b) }); if (press) b.setAttribute("aria-pressed", "false"); top.append(b); return b; };
  const flip = b => { const v = b.getAttribute("aria-pressed") !== "true"; b.setAttribute("aria-pressed", v); return v; };
  const choose = (label, list, fn) => { const s = el("select"); s.setAttribute("aria-label", label); for (const [v, t] of list) s.add(new Option(t, v)); s.onchange = () => fn(s.value, s); top.append(s); return s; };
  let measuring = false, ends = [];
  const unmark = () => { ends = []; marks.children.forEach(m => m.geometry.dispose()); marks.clear(); };
  button("Measure", b => { measuring = flip(b); unmark(); render(); say(measuring ? "Press two points of the part." : ""); draw.domElement.style.cursor = measuring ? "crosshair" : ""; }, true);
  let down = null;
  draw.domElement.addEventListener("pointerdown", e => { down = [e.clientX, e.clientY]; });
  draw.domElement.addEventListener("pointerup", e => {
    if (!measuring || !down || Math.hypot(e.clientX - down[0], e.clientY - down[1]) > 5) return;
    const r = draw.domElement.getBoundingClientRect(), ray = new T.Raycaster();
    ray.setFromCamera(new T.Vector2((e.clientX - r.left) / r.width * 2 - 1, 1 - (e.clientY - r.top) / r.height * 2), eye);
    const hit = ray.intersectObject(body.children[0]).find(h => axis.value === "" || cut.distanceToPoint(h.point) >= 0);
    if (!hit) return;
    // A corner nearby is what is meant.
    let at = hit.point.clone(), near = span() / 40;
    const p = corners, i = hit.faceIndex * 9;
    for (let k = 0; k < 9; k += 3) { const v = new T.Vector3(p[i + k], p[i + k + 1], p[i + k + 2]), d = v.distanceTo(hit.point); if (d < near) { near = d; at = v; } }
    if (ends.length > 1) unmark();
    ends.push(at);
    const ball = new T.Mesh(new T.SphereGeometry(span() / 90, 16, 12), new T.MeshBasicMaterial({ color: 0xe5484d, depthTest: false }));
    ball.position.copy(at);
    ball.renderOrder = 2;
    marks.add(ball);
    if (ends.length > 1) {
      const l = new T.Line(new T.BufferGeometry().setFromPoints(ends), new T.LineBasicMaterial({ color: 0xe5484d, depthTest: false })), d = ends[1].clone().sub(ends[0]);
      l.renderOrder = 2;
      marks.add(l);
      say(`${mm(d.length())} ${unit} apart (${mm(Math.abs(d.x))} across, ${mm(Math.abs(d.y))} deep, ${mm(Math.abs(d.z))} high).`);
    } else say("Now the other point.");
    render();
  });
  const depth = el("input", { type: "range", min: 0, max: 100, value: 50, hidden: true });
  depth.setAttribute("aria-label", "Where it is cut");
  const slice = () => {
    const k = "xyz".indexOf(axis.value), on = axis.value !== "";
    depth.hidden = !on;
    for (const m of [skin, inside]) { m.clippingPlanes = on ? [cut] : []; m.needsUpdate = true; }
    if (!on || !facts.count) return;
    const at = facts.lo[k] + facts.size[k] * depth.value / 100;
    cut.normal.set(k === 0 ? -1 : 0, k === 1 ? 1 : 0, k === 2 ? -1 : 0);
    cut.constant = k === 1 ? -at : at;
    depth.setAttribute("aria-valuetext", mm(at) + " " + unit);
  };
  const axis = choose("Cut it open", [["", "Whole"], ["x", "Cut from the side"], ["y", "Cut from the front"], ["z", "Cut from the top"]], () => { slice(); render(); });
  top.append(depth);
  depth.oninput = () => { slice(); render(); };
  choose("Look at it", [["", "View"], ["iso", "From a corner"], ["front", "Front"], ["side", "Side"], ["top", "Top"], ["under", "From below"]], (v, s) => { look(...{ iso: [1, -1.3, 0.8], front: [0, -1, 0.0001], side: [1, 0, 0.0001], top: [0, -0.0001, 1], under: [0, -0.0001, -1] }[v] || [1, -1.3, 0.8]); s.value = ""; });
  button("Wireframe", b => { skin.wireframe = flip(b); render(); }, true);

  // --- files
  const give = (data, ext, type) => { const a = el("a", { href: URL.createObjectURL(new Blob([data], { type })), download: title.replace(/[\\/:*?"<>|]/g, "-") + ext }); document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(a.href), 60000); };
  // shared gives each corner once, and the triangles by the corners' numbers.
  const shared = () => {
    const seen = new Map(), points = [], tris = [];
    for (let i = 0; i < corners.length; i += 9) {
      const t = [0, 3, 6].map(k => { const v = [...corners.subarray(i + k, i + k + 3)].map(n => +n.toFixed(5)), key = v.join(" "); if (!seen.has(key)) { seen.set(key, points.length); points.push(v); } return seen.get(key); });
      if (t[0] !== t[1] && t[1] !== t[2] && t[0] !== t[2]) tris.push(t);
    }
    return { points, tris };
  };
  const stl = () => {
    const n = corners.length / 9, b = new DataView(new ArrayBuffer(84 + 50 * n));
    b.setUint32(80, n, true);
    for (let i = 0; i < n; i++) {
      const c = corners.subarray(i * 9, i * 9 + 9), u = [c[3] - c[0], c[4] - c[1], c[5] - c[2]], v = [c[6] - c[0], c[7] - c[1], c[8] - c[2]], m = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]], l = Math.hypot(...m) || 1;
      [...m.map(x => x / l), ...c].forEach((x, k) => b.setFloat32(84 + i * 50 + k * 4, x, true));
    }
    return b.buffer;
  };
  const sums = Uint32Array.from({ length: 256 }, (_, n) => { for (let k = 0; k < 8; k++) n = n & 1 ? n >>> 1 ^ 0xedb88320 : n >>> 1; return n >>> 0; });
  // zip packs a few texts without squeezing them.
  const zip = files => {
    const parts = [], list = [];
    let at = 0;
    for (const [name, text] of files) {
      const n = new TextEncoder().encode(name), d = new TextEncoder().encode(text);
      let sum = ~0;
      for (const x of d) sum = sums[(sum ^ x) & 255] ^ sum >>> 8;
      const head = (sig, more, tail) => { const v = new DataView(new ArrayBuffer(sig === 0x04034b50 ? 30 : 46)); v.setUint32(0, sig, true); let p = 4; for (const [size, val] of [...more, [2, 20], [2, 0x800], [2, 0], [2, 0], [2, 33], [4, ~sum >>> 0], [4, d.length], [4, d.length], [2, n.length], [2, 0], ...tail]) { size === 2 ? v.setUint16(p, val, true) : v.setUint32(p, val, true); p += size; } return new Uint8Array(v.buffer); };
      const one = head(0x04034b50, [], []);
      list.push(head(0x02014b50, [[2, 20]], [[2, 0], [2, 0], [2, 0], [4, 0], [4, at]]), n);
      parts.push(one, n, d);
      at += one.length + n.length + d.length;
    }
    const size = list.reduce((s, x) => s + x.length, 0), end = new DataView(new ArrayBuffer(22));
    end.setUint32(0, 0x06054b50, true);
    end.setUint16(8, files.length, true);
    end.setUint16(10, files.length, true);
    end.setUint32(12, size, true);
    end.setUint32(16, at, true);
    return new Blob([...parts, ...list, end.buffer]);
  };
  const threemf = () => {
    const { points, tris } = shared(), head = '<?xml version="1.0" encoding="UTF-8"?>\n', plain = title.replace(/[<>&"]/g, " ");
    return zip([["[Content_Types].xml", head + '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/></Types>'],
      ["_rels/.rels", head + '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/></Relationships>'],
      ["3D/3dmodel.model", head + `<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02"><metadata name="Title">${plain}</metadata><resources><object id="1" type="model" name="${plain}"><mesh><vertices>${points.map(p => `<vertex x="${p[0]}" y="${p[1]}" z="${p[2]}"/>`).join("")}</vertices><triangles>${tris.map(t => `<triangle v1="${t[0]}" v2="${t[1]}" v3="${t[2]}"/>`).join("")}</triangles></mesh></object></resources><build><item objectid="1"/></build></model>`]]);
  };
  const obj = () => { const { points, tris } = shared(); return "o " + title.replace(/\s+/g, "_") + "\n" + points.map(p => "v " + p.join(" ")).join("\n") + "\n" + tris.map(t => "f " + t.map(n => n + 1).join(" ")).join("\n") + "\n"; };
  const save = choose("Save it", [["", "Save as"], ["stl", "STL"], ["3mf", "3MF"], ["obj", "OBJ"]], (v, s) => { if (v === "stl") give(stl(), ".stl", "model/stl"); if (v === "3mf") give(threemf(), ".3mf", "model/3mf"); if (v === "obj") give(obj(), ".obj", "text/plain"); s.value = ""; });
  save.disabled = true;

  // --- its values
  const values = Object.fromEntries((o.controls || []).map(k => [k.name, k.value]));
  // What is wrong is said beside the last one that could be made, or alone.
  const remake = async first => {
    try { put(await o.make({ ...values }), !facts.count || first); save.disabled = !facts.count; return true; }
    catch (e) { const s = "With these values it can't be made: " + e.message + "."; facts.count ? say(s) : foot.textContent = s; }
  };
  for (const k of o.controls || []) {
    const i = el("input", { type: "range", min: k.min, max: k.max, step: k.step || 1, value: k.value }), n = el("output", { textContent: mm(k.value) });
    i.oninput = () => { values[k.name] = Number(i.value); n.textContent = mm(values[k.name]); clearTimeout(i.due); i.due = setTimeout(remake, 60); };
    set.append(el("label", {}, k.label || k.name, i, n));
  }
  new ResizeObserver(() => { const w = view.clientWidth, h = view.clientHeight; if (!w || !h) return; eye.aspect = w / h; eye.updateProjectionMatrix(); draw.setSize(w, h); render(); }).observe(view);
  foot.textContent = "Loading…";
  try {
    if (!o.make) put(o.geometry || await read(o.src), true);
    else if (!await remake(true)) throw null;
    if (!facts.count) throw new Error("there is nothing in it");
    save.disabled = false;
  } catch (e) { if (e) foot.textContent = "This part can't be shown: " + e.message + "."; }
  return { set: put, look, facts: () => facts, corners: () => corners, files: { stl, threemf, obj } };
};

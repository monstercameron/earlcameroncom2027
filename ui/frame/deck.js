// Slides: text is made to fit, "Present" shows them one at a time, "Present
// with notes" also opens a window for the speaker, and the owner changes
// them in place.
(() => {
  const c = CONFIG, tools = document.querySelector("[data-tools-row]"), go = document.querySelector("[data-present]"), speaker = location.hash === "#speaker" && c.owner;
  let deck, all, at = 0, on = false, steps = false, came = Infinity;
  const fit = s => {
    const box = s.firstElementChild;
    const over = x => x.scrollHeight > x.clientHeight + 1 || x.scrollWidth > x.clientWidth + 1;
    for (let k = 100; k > 40; k -= 5) {
      box.style.setProperty("--k", k / 100);
      if (!over(box)) break;
    }
  };
  const sizes = new ResizeObserver(() => all.forEach(fit));
  const setup = () => {
    deck = document.querySelector("[data-deck]");
    all = [...deck.querySelectorAll("[data-slide]")];
    sizes.disconnect();
    sizes.observe(deck);
    all.forEach(fit);
    if (!chat.can) deck.querySelectorAll('[data-do="ask"]').forEach(b => b.remove());
    if (deck.hasAttribute("data-can") && !speaker) deck.querySelectorAll("[data-at]").forEach(x => { x.contentEditable = "plaintext-only"; x.spellcheck = true; });
  };
  const line = "BroadcastChannel" in window && c.owner ? new BroadcastChannel("deck " + c.id) : null;
  const tell = m => line?.postMessage(m);
  // Step by step, a slide's points come one at a time. came is how many of
  // them are there.
  const points = s => {
    const kinds = "li,p,img,figure,pre,table,blockquote", l = steps && !["title", "section"].includes(s.dataset.layout) ? [...s.querySelectorAll(kinds)].filter(x => !x.parentElement.closest(kinds) && !x.matches("[data-tools]")) : [];
    return l.length > 1 ? l : [];
  };
  const show = (n, quiet, many = Infinity) => {
    at = Math.max(0, Math.min(all.length - 1, n));
    came = many;
    all.forEach(s => s.querySelectorAll("[data-wait],[data-new]").forEach(x => { x.removeAttribute("data-wait"); x.removeAttribute("data-new"); }));
    if (on || speaker) points(all[at]).forEach((x, i) => x.toggleAttribute("data-wait", i >= came));
    all.forEach((s, i) => { s.toggleAttribute("data-now", (on || speaker) && i === at); s.toggleAttribute("data-next", speaker && i === at + 1); });
    if (on) { all[at].focus(); fit(all[at]); }
    if (speaker) panel();
    if (!quiet) tell({ at, came, steps });
  };
  const forth = () => {
    const l = points(all[at]);
    if (came >= l.length) { if (at + 1 < all.length) show(at + 1, false, 0); return; }
    show(at, false, came + 1);
    if (on) { l[came - 1].dataset.new = ""; l[came - 1].tabIndex = -1; l[came - 1].focus({ preventScroll: true }); } // so that it is read out
  };
  const back = () => {
    const n = Math.min(came, points(all[at]).length);
    if (n > 0) show(at, false, n - 1);
    else if (at > 0) show(at - 1);
  };
  const keys = e => {
    const k = e.key;
    if (["ArrowRight", "ArrowDown", "PageDown", " ", "Enter"].includes(k)) forth();
    else if (["ArrowLeft", "ArrowUp", "PageUp", "Backspace"].includes(k)) back();
    else if (k === "Home") show(0);
    else if (k === "End") show(all.length - 1);
    else return false;
    e.preventDefault();
    return true;
  };

  // --- the speaker's window: this slide, the next one, the notes, the time.
  let panel = () => {};
  if (speaker) {
    document.documentElement.toggleAttribute("data-speaker", true);
    const box = document.createElement("div"), clock = document.createElement("div"), words = document.createElement("p"), time = document.createElement("output"), place = document.createElement("span");
    const b = (t, fn) => { const x = document.createElement("button"); x.type = "button"; x.textContent = t; x.onclick = fn; return x; };
    let from = Date.now();
    const two = n => String(n).padStart(2, "0");
    const tick = () => { const s = Math.floor((Date.now() - from) / 1000); time.textContent = (s >= 3600 ? Math.floor(s / 3600) + ":" : "") + two(Math.floor(s / 60) % 60) + ":" + two(s % 60); };
    box.dataset.panel = "";
    clock.dataset.clock = "";
    words.dataset.words = "";
    words.tabIndex = 0;
    time.setAttribute("aria-live", "off");
    time.setAttribute("aria-label", "Time since the start");
    place.setAttribute("role", "status");
    clock.append(time, place, b("Back", back), b("Next", forth), b("Start the clock again", () => { from = Date.now(); tick(); }));
    box.append(clock, words);
    document.querySelector("main").append(box);
    panel = () => {
      place.textContent = "Slide " + (at + 1) + " of " + all.length + (at + 1 < all.length ? "" : ", the last one");
      let n = all[at].nextElementSibling;
      while (n && !n.matches("[data-slide],[data-notes]")) n = n.nextElementSibling;
      const t = n?.matches("[data-notes]") ? n.querySelector("textarea,p") : null;
      words.textContent = (t && (t.value ?? t.textContent)) || "No notes for this slide.";
      requestAnimationFrame(() => all.forEach(fit));
    };
    setup();
    show(0, true);
    tick();
    setInterval(tick, 500);
    addEventListener("keydown", e => { if (!e.target.closest("button")) keys(e); });
    if (line) line.onmessage = e => { if ("at" in e.data) { steps = !!e.data.steps; show(e.data.at, true, e.data.came); } if (e.data.over) close(); };
    tell({ hello: true });
    return;
  }

  // --- presenting
  const set = v => {
    on = v;
    deck.toggleAttribute("data-on", on);
    if (c.edit) deck.querySelectorAll("[data-at]").forEach(x => { x.contentEditable = on ? "false" : "plaintext-only"; });
    show(at);
    fill.hidden = !on || !!document.fullscreenElement || !document.fullscreenEnabled;
    if (!on) { all[at].scrollIntoView({ block: "center" }); go.focus(); tell({ over: true }); }
  };
  // Opening the speaker's window uses up the press that a browser wants to
  // see before it fills the screen, so that takes another one.
  const fill = document.createElement("button");
  fill.type = "button";
  fill.dataset.fill = "";
  fill.textContent = "Fill the screen";
  fill.hidden = true;
  fill.onclick = async e => { e.stopPropagation(); try { await document.documentElement.requestFullscreen(); } catch {} fill.hidden = true; all[at].focus(); };
  document.querySelector("main").append(fill);
  const start = async () => {
    const seen = all.findIndex(s => s.getBoundingClientRect().bottom > innerHeight / 3);
    at = seen < 0 ? 0 : seen;
    try { await document.documentElement.requestFullscreen(); } catch {}
    set(true);
    if (points(all[at]).length) show(at, false, 0);
  };
  go.onclick = start;
  const one = tools.querySelector('[data-do="steps"]'), pick = v => { steps = v; one.setAttribute("aria-pressed", v); };
  let kept = false;
  try { kept = localStorage.getItem("steps " + c.id) === "yes"; } catch {}
  pick(kept);
  one.onclick = () => { pick(!steps); try { localStorage.setItem("steps " + c.id, steps ? "yes" : "no"); } catch {} };
  if (line) line.onmessage = e => { if (e.data.hello && on) tell({ at, came, steps }); if ("at" in e.data && on) show(e.data.at, true, e.data.came); };
  document.addEventListener("fullscreenchange", () => { if (document.fullscreenElement) fill.hidden = true; if (!document.fullscreenElement && on) set(false); });
  addEventListener("keydown", e => {
    if (!on) return;
    if (e.key === "Escape") { if (document.fullscreenElement) document.exitFullscreen(); set(false); e.preventDefault(); }
    else keys(e);
  });
  let x = 0;
  document.addEventListener("pointerdown", e => { x = e.clientX; });
  document.addEventListener("click", e => {
    if (!on || e.target.closest("a") || !e.target.closest("[data-deck]")) return;
    const d = e.clientX - x;
    (Math.abs(d) > 40 ? d > 0 : e.clientX < innerWidth / 3) ? back() : forth();
  });
  setup();
  document.fonts.ready.then(() => all.forEach(fit));
  tools.addEventListener("click", e => {
    if (!e.target.closest('[data-do="speaker"]')) return;
    const w = open("/canvas/" + c.id + location.search + "#speaker", "deck-" + c.id, "popup,width=1100,height=760");
    if (!w) document.querySelector("[data-said]").textContent = "The browser blocked the window with the notes";
    start();
  });
  if (!c.edit) return;

  // --- changing them
  let busy = false, next = null;
  const near = el => { let s = el; while (s && !s.matches("[data-slide]")) s = s.previousElementSibling; return all.indexOf(s); };
  const slideOf = el => { const s = el.closest("[data-slide]"); return s ? all.indexOf(s) : near(el.closest("[data-under],[data-notes]")); };
  const take = html => {
    const t = document.createElement("template"), el = document.activeElement, here = el?.closest?.("[data-deck]") && el;
    const open = [...deck.querySelectorAll("[data-notes]")].map(d => d.open);
    const kept = here && { slide: slideOf(here), do: here.dataset.do, at: here.dataset.at, text: here.matches("textarea") ? here.value : here.textContent, spot: here.selectionStart, src: here.dataset.src };
    t.innerHTML = html;
    busy = true;
    deck.replaceWith(t.content.firstElementChild);
    setup();
    deck.querySelectorAll("[data-notes]").forEach((d, i) => { d.open = !!open[i]; });
    busy = false;
    if (on) { // the show began meanwhile
      next = null;
      deck.toggleAttribute("data-on", true);
      deck.querySelectorAll("[data-at]").forEach(x => { x.contentEditable = "false"; });
      show(at, true, came);
      return;
    }
    const go = next, i = Math.min(go?.slide ?? kept?.slide ?? 0, all.length - 1);
    next = null;
    if (go?.after != null) {
      const l = [...all[i].querySelectorAll("[data-at]")], n = l[l.findIndex(x => +x.dataset.at.split("-")[0] === go.after) + 1];
      if (n) { n.focus(); getSelection().selectAllChildren(n); if (go.added) n.dataset.added = ""; }
      return;
    }
    if (go) all[i].scrollIntoView({ block: "nearest" });
    if (!kept) return;
    const under = all[i].nextElementSibling;
    if (kept.do) (under.querySelector('[data-do="' + kept.do + '"]:not(:disabled)') || under.querySelector("button:not(:disabled)"))?.focus({ preventScroll: !go });
    else if (kept.at) {
      const n = [...all[i].querySelectorAll("[data-at]")].find(x => x.dataset.src === kept.src);
      if (n) { n.focus({ preventScroll: true }); if (n.textContent !== kept.text) n.textContent = kept.text; getSelection().selectAllChildren(n); getSelection().collapseToEnd(); }
    } else if (here.matches("textarea")) {
      const n = under.nextElementSibling.querySelector("textarea");
      n.value = kept.text;
      n.focus({ preventScroll: true });
      n.setSelectionRange(kept.spot, kept.spot);
    }
  };
  const { post, ask, undo, redo, hold, idle, me } = editor("/canvas/" + c.id + "/slides", tools, take, c.at, c.text);

  // More for a slide: pieces of Markdown at its end, and pictures.
  const bits = { table: "| One | Two |\n|---|---|\n| a | b |\n| c | d |", list: "- First\n- Second", text: "Some text", quote: "> Words worth quoting", column: "@@ next\n\nMore text" };
  // A slide goes by its number in what was on screen when it was chosen (h),
  // whatever has changed since.
  const slideText = async (n, h) => {
    await idle();
    const r = await fetch("/canvas/" + c.id + "/slides?n=" + n + "&by=" + me + "&at=" + encodeURIComponent(h.at || "")).then(r => r.json(), () => ({ error: "the server can't be reached" }));
    if (r.error) document.querySelector("[data-said]").textContent = "Not done: " + r.error;
    return r.text;
  };
  const reword = async (Slide, h, fn) => {
    const was = await slideText(Slide, h), Value = was === undefined ? null : await fn(was);
    if (Value != null) { next = { slide: Slide }; await post({ Do: "text", Slide, Value }, undefined, h.at); }
    h.free();
  };
  const put = (Slide, more, h = hold()) => reword(Slide, h, was => was.trim() + "\n\n" + more);
  const picture = async (Slide, file, h = hold()) => {
    const said = document.querySelector("[data-said]");
    said.textContent = "Adding the picture…";
    const r = await fetch("/canvas/" + c.id + "/picture?name=" + encodeURIComponent(file.name), { method: "POST", body: file }).then(r => r.json()).catch(() => ({ error: "the server can't be reached" }));
    if (r.error) { said.textContent = "Not added: " + r.error; return h.free(); }
    return put(Slide, "![" + (file.name || "Picture").replace(/\.\w+$/, "").replace(/[\[\]]/g, "") + "](/chat/file/" + r.id + ")", h);
  };
  const choose = Slide => { const h = hold(), i = document.createElement("input"); i.type = "file"; i.accept = "image/*"; i.dataset.pick = ""; i.hidden = true; i.onchange = () => { i.files[0] ? picture(Slide, i.files[0], h) : h.free(); i.remove(); }; i.oncancel = () => { h.free(); i.remove(); }; document.body.append(i); i.click(); };
  const dropped = (e, d) => {
    const s = e.target.closest?.("[data-slide],[data-under]"), f = [...d?.files || []].find(f => f.type.startsWith("image/"));
    if (!s || !f || on) return;
    e.preventDefault();
    if (e.type !== "dragover") picture(slideOf(s), f);
  };
  document.addEventListener("dragover", e => { if (e.target.closest?.("[data-slide]") && [...e.dataTransfer.items].some(i => i.kind === "file")) e.preventDefault(); });
  document.addEventListener("drop", e => dropped(e, e.dataTransfer));
  document.addEventListener("paste", e => dropped(e, e.clipboardData));

  // A piece shows its Markdown while it is being changed.
  const looks = new WeakMap();
  document.addEventListener("focusin", e => {
    const p = e.target.closest("[data-at]");
    if (!p || busy || on) return;
    looks.set(p, p.innerHTML);
    if (p.textContent !== p.dataset.src) {
      p.textContent = p.dataset.src;
      getSelection().selectAllChildren(p);
      getSelection().collapseToEnd();
    }
  });
  const commit = (p, value) => {
    const [From, To] = p.dataset.at.split("-").map(Number), Was = p.dataset.src;
    if ("added" in p.dataset && value.trim() === Was) value = ""; // a new item that nothing was made of
    if (value.trim() === Was) { p.innerHTML = looks.get(p) ?? p.innerHTML; return false; }
    p.dataset.src = value.trim();
    post({ Do: "put", Slide: slideOf(p), From, To, Was, Value: value });
    return true;
  };
  document.addEventListener("focusout", e => { const p = e.target.closest("[data-at]"); if (p && !busy && !on && p.isConnected) commit(p, p.innerText); });
  document.addEventListener("change", e => {
    const t = e.target.closest("[data-notes] textarea"), s = e.target.closest("select[data-do]");
    if (t) post({ Do: "notes", Slide: slideOf(t), Value: t.value });
    if (!s) return;
    const Value = s.value;
    if (s.dataset.do === "theme") post({ Do: "theme", Value });
    else if (s.dataset.do === "layout") post({ Do: "layout", Slide: slideOf(s), Value });
    else if (s.dataset.do === "put" && Value !== "?") { const Slide = slideOf(s); s.value = "?"; Value === "picture" ? choose(Slide) : put(Slide, bits[Value]); }
    else if (s.dataset.do === "add" && Value !== "?") { const Slide = slideOf(s); s.value = "?"; next = { slide: Slide + 1 }; post({ Do: "add", Slide, Value }); }
  });
  document.addEventListener("keydown", e => {
    if (on || e.target.closest("dialog,textarea")) return;
    const p = e.target.closest("[data-at]"), mod = e.ctrlKey || e.metaKey, key = e.key.toLowerCase();
    if (mod && key === "z" && !(p && p.textContent !== p.dataset.src)) { e.preventDefault(); e.shiftKey ? redo() : undo(); return; }
    if (mod && key === "y") { e.preventDefault(); redo(); return; }
    if (!p) return;
    if (e.key === "Escape") { p.textContent = p.dataset.src; p.blur(); e.preventDefault(); return; }
    if (mod && (key === "b" || key === "i")) {
      e.preventDefault();
      const s = String(getSelection()), m = key === "b" ? "**" : "*";
      if (s) document.execCommand("insertText", false, s.startsWith(m) && s.endsWith(m) && s.length > 2 * m.length ? s.slice(m.length, -m.length) : m + s + m);
      return;
    }
    if (e.key !== "Enter" || e.shiftKey || p.tagName === "P" && !p.closest("li")) return;
    e.preventDefault();
    if (p.closest("li")) {
      // Enter in a list goes on with the next item.
      const r = getSelection().getRangeAt(0), rest = document.createRange();
      rest.selectNodeContents(p);
      rest.setStart(r.endContainer, r.endOffset);
      const after = rest.toString().trim(), before = p.innerText.slice(0, p.innerText.length - rest.toString().length).trim();
      if (before) {
        next = { slide: slideOf(p), after: +p.dataset.at.split("-")[0], added: !after };
        if (commit(p, before + "\n" + (after || "Another point"))) { busy = true; p.blur(); busy = false; return; }
        next = null;
      }
    }
    p.blur();
  });
  document.addEventListener("click", async e => {
    const b = e.target.closest("button[data-do]");
    if (!b) return;
    const what = b.dataset.do;
    if (what === "undo") return undo();
    if (what === "redo") return redo();
    if (!b.closest("[data-under]")) return;
    const Slide = slideOf(b);
    if (what === "up" || what === "down") { const To = Slide + (what === "up" ? -1 : 1); next = { slide: To }; return post({ Do: "move", Slide, To }); }
    if (what === "copy") { next = { slide: Slide + 1 }; return post({ Do: "copy", Slide }); }
    if (what === "delete") return post({ Do: "delete", Slide });
    if (what === "ask") {
      const h = hold(), of = all.length, t = await slideText(Slide, h);
      h.free();
      return t === undefined ? undefined : chat.ask("Slide " + (Slide + 1) + " of " + of, t);
    }
    if (what === "text") return reword(Slide, hold(), async value => (await ask("The text of slide " + (Slide + 1) + ", in Markdown", [{ label: "Text", name: "text", rows: 14, value }], "Save"))?.text);
  });
})();

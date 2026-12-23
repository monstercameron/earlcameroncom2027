// Runs first in every page the model writes, inside its sandbox. It gives the
// page storage that works (its origin is opaque, so the browser refuses it),
// its database, the model, and ways out: links, downloads, its height and its
// errors go to the page around it (outer.js) as messages.
// The page's policy stops every way out but calls between browsers and, in
// Lockdown (here), voices that the browser's maker makes. A frame that the page
// writes itself has the page's policy but not this script, so it is put there.
(function guard(here) {
  for (const k of ["RTCPeerConnection", "webkitRTCPeerConnection"]) delete window[k];
  if (window.SpeechSynthesis) {
    const speak = SpeechSynthesis.prototype.speak;
    SpeechSynthesis.prototype.speak = function (u) {
      if (here && !(u.voice && u.voice.localService)) {
        const lang = (u.lang || document.documentElement.lang || navigator.language).slice(0, 2).toLowerCase();
        u.voice = this.getVoices().find(v => v.localService && v.lang.slice(0, 2).toLowerCase() === lang) || null;
        if (!u.voice) { setTimeout(() => u.dispatchEvent(new SpeechSynthesisErrorEvent("error", { utterance: u, error: "voice-unavailable" }))); return; }
      }
      return speak.call(this, u);
    };
  }
  const own = Object.getOwnPropertyDescriptor(HTMLIFrameElement.prototype, "srcdoc"), get = Element.prototype.getAttribute, set = Element.prototype.setAttribute;
  const code = "<script>(" + guard + ")(", first = () => code + here + ")<\/script>", top = /^\s*(<!doctype[^>]*>)?/i;
  const safe = s => (s = String(s)).replace(top, "").startsWith(first()) ? s : s.replace(top, m => m + first());
  Object.defineProperty(HTMLIFrameElement.prototype, "srcdoc", { ...own, set(v) { own.set.call(this, safe(v)); } });
  Element.prototype.setAttribute = function (k, v) { return set.call(this, k, this instanceof HTMLIFrameElement && String(k).toLowerCase() === "srcdoc" ? safe(v) : v); };
  const see = root => {
    const frames = root.getElementsByTagName ? root.getElementsByTagName("iframe") : null;
    const look = () => {
      for (const f of frames || root.querySelectorAll("iframe")) {
        const s = get.call(f, "srcdoc");
        if (s !== null && safe(s) !== s) own.set.call(f, safe(s));
      }
    };
    new MutationObserver(look).observe(root, { childList: true, subtree: true, attributes: true, attributeFilter: ["srcdoc"] });
  };
  see(document);
  const shadow = Element.prototype.attachShadow;
  Element.prototype.attachShadow = function (o) { const r = shadow.call(this, o); see(r); return r; };
  addEventListener("message", e => {
    if (e.source !== parent || !e.data || !e.data.canvasHere) return;
    here = true;
    window.speechSynthesis?.cancel();
    for (const f of document.querySelectorAll("iframe")) f.contentWindow?.postMessage(e.data, "*");
  });
})(document.currentScript.hasAttribute("data-here"));
(() => {
  const tell = m => parent.postMessage(m, "*");
  const make = (start, save) => {
    const m = new Map(Object.entries(start));
    let due = 0;
    const changed = () => {
      if (!save || due) return;
      due = 1;
      queueMicrotask(() => { due = 0; save(JSON.stringify(Object.fromEntries(m))); });
    };
    const s = {
      getItem: k => m.has(k = String(k)) ? m.get(k) : null,
      setItem(k, v) { m.set(String(k), String(v)); changed(); },
      removeItem(k) { if (m.delete(String(k))) changed(); },
      clear() { m.clear(); changed(); },
      key: i => [...m.keys()][i] ?? null,
    };
    return new Proxy(s, {
      get: (t, k) => k === "length" ? m.size : k in t ? t[k] : typeof k === "string" ? m.get(k) : undefined,
      set: (t, k, v) => (t.setItem(k, v), true),
      deleteProperty: (t, k) => (t.removeItem(k), true),
      has: (t, k) => k in t || m.has(k),
      ownKeys: () => [...m.keys()],
      getOwnPropertyDescriptor: (t, k) => m.has(k) ? { value: m.get(k), writable: true, enumerable: true, configurable: true } : undefined,
    });
  };
  // What it saved last time is the frame's name, so it is there at once.
  let from = {}, start = {};
  try { from = JSON.parse(name) || {}; start = JSON.parse(from.saved) || {}; } catch {}
  const asked = new Map();
  let n = 0;
  const call = (kind, body) => new Promise((ok, no) => { asked.set(++n, [ok, no]); tell({ [kind]: { n, ...body } }); });
  addEventListener("message", e => {
    const d = e.source === parent && e.data && e.data.canvasRows;
    if (!d || !asked.has(d.n)) return;
    e.stopImmediatePropagation();
    const [ok, no] = asked.get(d.n);
    asked.delete(d.n);
    d.error ? no(new Error(d.error)) : ok(d.out);
  });
  const give = (k, v) => Object.defineProperty(window, k, { value: v, configurable: true });
  const local = make(start, v => tell({ canvas: v }));
  give("localStorage", local);
  give("sessionStorage", make({}));
  give("db", Object.freeze({ owner: !!from.owner, run: (query, values = {}) => call("canvasQuery", { query: String(query), values: JSON.stringify(values) }) }));
  const ask = async (prompt, o = {}) => (await call("canvasAsk", { prompt: typeof prompt === "string" ? prompt : JSON.stringify(prompt), system: String(o.system || "") })).text;
  const tool = (name, args = {}) => call("canvasTool", { tool: String(name), args: JSON.stringify(args) });
  // The owner's notebook. outer.js says when it was changed elsewhere.
  const book = (what, args = {}) => call("canvasBook", { what, args: JSON.stringify(args) }), changed = new Set();
  const idOf = e => String(e && e.id || e);
  const notebook = Object.freeze({
    list: (q = {}) => book("list", q),
    save: e => Array.isArray(e) ? e.reduce(async (done, v) => [...await done, await book("save", v)], Promise.resolve([])) : book("save", e),
    tick: (id, done = true) => book("tick", { id: idOf(id), done: !!done }),
    remove: id => book("remove", { id: idOf(id) }),
    restore: id => book("restore", { id: idOf(id) }),
    onChange(fn) { changed.add(fn); tell({ canvasBookWatch: true }); return () => changed.delete(fn); },
  });
  addEventListener("message", e => {
    if (e.source === parent && e.data && e.data.canvasBookChanged) for (const fn of changed) fn();
  });
  const glimmer = { owner: !!from.owner, ask, tool, notebook, send: text => tell({ canvasSend: String(text) }), submit: text => call("canvasSubmit", { text: String(text) }), source: from.source };
  give("glimmer", glimmer);
  // The names other chat apps use, so pages made there work here.
  give("claude", { complete: ask });
  give("storage", {
    get: async k => local.getItem(k) === null ? null : { key: k, value: local.getItem(k) },
    set: async (k, v) => (local.setItem(k, v), { key: k, value: String(v) }),
    delete: async k => (local.removeItem(k), { key: k, deleted: true }),
    list: async (p = "") => ({ keys: Object.keys(local).filter(k => k.startsWith(p)) }),
  });
  let told = 0;
  const wrong = m => { if (m && told++ < 5) tell({ canvasError: String(m).slice(0, 2000) }); };
  addEventListener("error", e => {
    if (e.target !== window && e.target.src) return wrong("Couldn't load " + String(e.target.src).slice(0, 200));
    if (/ResizeObserver loop/.test(e.message)) return;
    wrong((e.message || "Error") + (e.lineno ? " (line " + e.lineno + ")" : ""));
  }, true);
  addEventListener("unhandledrejection", e => wrong(e.reason && e.reason.message || e.reason));
  // The frame can't leave its page, so links open outside it, if the reader agrees.
  addEventListener("click", e => {
    const a = e.target.closest && e.target.closest("a[href]");
    if (!a || a.hasAttribute("download") || !/^https?:|^mailto:/i.test(a.getAttribute("href"))) return;
    e.preventDefault();
    tell({ canvasLink: a.href });
  });
  give("open", u => { tell({ canvasLink: new URL(u, "https://invalid/").href }); return null; });
  addEventListener("DOMContentLoaded", () => {
    let was = 0;
    const size = () => {
      const h = Math.ceil(Math.max(document.body.getBoundingClientRect().bottom + scrollY, document.body.scrollHeight));
      if (Math.abs(h - was) > 2) tell({ canvasHeight: was = h });
    };
    new ResizeObserver(size).observe(document.body);
    size();
  });
})();

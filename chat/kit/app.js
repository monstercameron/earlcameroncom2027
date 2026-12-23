// What an app in a reply is made of (the show_app tool). Fields work things
// out without a script: <output data-value="price * qty" data-format="money:EUR">.
// What the reader enters is kept, and a form can send its answers to the chat.
(() => {
  const $ = (s, el = document) => [...el.querySelectorAll(s)];
  const key = s => String(s).trim().replace(/\W+/g, "_").replace(/^(?=\d)/, "_");
  const numeric = s => s !== "" && !/^0\d/.test(s) && isFinite(s) ? Number(s) : s;
  const isField = e => e.matches && e.matches("input[name],select[name],textarea[name]") && !/^(submit|button|reset|image|file|password|hidden)$/.test(e.type);
  const named = n => $("[name]").filter(e => isField(e) && key(e.name) === n);

  const read = n => {
    const l = named(n), e = l[0];
    if (!e) return;
    if (e.type === "radio") return numeric((l.find(x => x.checked) || { value: "" }).value);
    if (e.type === "checkbox") return l.length > 1 ? l.filter(x => x.checked).map(x => numeric(x.value)) : e.checked;
    if (e.type === "number" || e.type === "range") return e.value === "" ? NaN : Number(e.value);
    if (e.multiple && e.options) return [...e.selectedOptions].map(o => numeric(o.value));
    return e.tagName === "SELECT" ? numeric(e.value) : e.value;
  };

  const day = v => v instanceof Date ? v : typeof v === "string" && /^\d{4}-\d\d-\d\d$/.test(v) ? new Date(v + "T00:00") : new Date(v);
  const list = a => a.length === 1 && Array.isArray(a[0]) ? a[0] : a;
  const help = {
    round: (x, n = 0) => Math.round((x + Number.EPSILON) * 10 ** n) / 10 ** n,
    sum: (...a) => list(a).reduce((t, x) => t + (Number(x) || 0), 0),
    mean: (...a) => help.sum(...a) / list(a).length,
    days: (a, b) => Math.round((day(b) - day(a)) / 864e5),
    today: () => { const d = new Date(); return new Date(d - d.getTimezoneOffset() * 6e4).toISOString().slice(0, 10); },
    // what a loan costs each period: rate for one period, how many, how much
    pmt: (rate, n, amount) => rate === 0 ? amount / n : amount * rate / (1 - (1 + rate) ** -n),
    format: (v, how) => format(v, how),
  };
  for (const k of Object.getOwnPropertyNames(Math)) help[k] ??= Math[k];

  const outs = () => $("[data-value]");
  let done = new Map(), busy = new Set();
  const outNamed = n => outs().find(o => (o.getAttribute("name") || o.id) && key(o.getAttribute("name") || o.id) === n);
  const scope = new Proxy({}, {
    has: (_, k) => typeof k === "string" && (named(k).length > 0 || !!outNamed(k) || k in help),
    get: (_, k) => {
      if (typeof k !== "string") return;
      if (named(k).length) return read(k);
      const o = outNamed(k);
      return o ? value(o) : help[k];
    },
  });
  const made = new Map(), told = new Set();
  const work = (expr, what) => {
    try {
      if (!made.has(expr)) made.set(expr, new Function("v", "with (v) { return (" + expr + "\n) }"));
      return made.get(expr)(scope);
    } catch (e) {
      if (!told.has(expr)) { told.add(expr); setTimeout(() => { throw new Error(what + '="' + expr + '": ' + e.message); }); }
    }
  };
  const value = o => {
    if (done.has(o)) return done.get(o);
    if (busy.has(o)) return NaN;
    busy.add(o);
    const v = work(o.dataset.value, "data-value");
    busy.delete(o);
    done.set(o, v);
    return v;
  };

  const format = (v, how = "") => {
    if (v === undefined || v === null || typeof v === "number" && !isFinite(v)) return "–";
    let [kind, more = ""] = String(how).split(":");
    if (/^[A-Z]{3}$/.test(kind)) [kind, more] = ["money", kind];
    if (more && kind === "money" && !/^[A-Z]{3}$/.test(more) && more in scope) more = scope[more];
    const n = (x, o) => new Intl.NumberFormat(undefined, o).format(x);
    const places = more === "" ? {} : { minimumFractionDigits: +more, maximumFractionDigits: +more };
    if (kind === "date" || kind === "time") { const d = day(v); return isNaN(d) ? "–" : kind === "date" ? d.toLocaleDateString(undefined, { dateStyle: "long" }) : d.toLocaleTimeString(undefined, { timeStyle: "short" }); }
    if (typeof v === "boolean") return v ? "Yes" : "No";
    if (typeof v !== "number") return Array.isArray(v) ? v.join(", ") : String(v);
    switch (kind) {
      case "money": try { return n(v, { style: "currency", currency: more || "USD" }); } catch { return n(v, { minimumFractionDigits: 2, maximumFractionDigits: 2 }); }
      case "percent": return n(v, { style: "percent", maximumFractionDigits: 1, ...places });
      case "int": return n(v, { maximumFractionDigits: 0 });
      case "duration": { const s = Math.max(0, Math.round(v)), p = x => String(x).padStart(2, "0"), h = Math.floor(s / 3600); return (h ? h + ":" + p(Math.floor(s / 60) % 60) : Math.floor(s / 60)) + ":" + p(s % 60); }
    }
    return n(v, more !== "" ? places : v && Math.abs(v) < 1 ? { maximumSignificantDigits: 3 } : { maximumFractionDigits: 2 });
  };

  const hooks = [];
  const put = (e, k, v) => { if (e[k] !== v) e[k] = v; };
  const update = () => {
    done = new Map();
    for (const e of $("[data-max]")) { const v = work(e.dataset.max, "data-max"); if (isFinite(v)) put(e, "max", e.matches("input") ? String(v) : v); }
    for (const o of outs()) {
      const v = value(o);
      if (o.matches("meter,progress")) put(o, "value", isFinite(v) ? Number(v) : 0);
      else if (o.matches("input,select,textarea")) put(o, "value", v == null || Number.isNaN(v) ? "" : String(v));
      else put(o, "textContent", format(v, o.dataset.format));
    }
    for (const e of $("[data-show]")) put(e, "hidden", !work(e.dataset.show, "data-show"));
    for (const e of $(".slide>input[type=range]")) put(e.nextElementSibling, "textContent", format(Number(e.value), e.dataset.format));
    for (const fn of hooks) fn(scope);
  };

  // What was entered is kept from one visit to the next.
  const KEPT = "fields";
  const keepable = e => isField(e) && !e.closest("[data-keep=no]") && !e.matches("[data-value]");
  const store = () => {
    const all = {};
    for (const e of $("[name]").filter(keepable)) {
      if (e.type === "radio") { if (e.checked) all[e.name] = e.value; }
      else if (e.type === "checkbox") (all[e.name] ??= []).push(e.checked);
      else all[e.name] = e.multiple && e.options ? [...e.selectedOptions].map(o => o.value) : e.value;
    }
    localStorage.setItem(KEPT, JSON.stringify(all));
  };
  const restore = () => {
    let all = {};
    try { all = JSON.parse(localStorage.getItem(KEPT)) || {}; } catch {}
    const nth = {};
    for (const e of $("[name]").filter(keepable)) {
      const v = Object.hasOwn(all, e.name) ? all[e.name] : undefined;
      if (v === undefined) continue;
      if (e.type === "radio") e.checked = e.value === v;
      else if (e.type === "checkbox") e.checked = !!v[nth[e.name] = (nth[e.name] ?? -1) + 1];
      else if (e.multiple && e.options) for (const o of e.options) o.selected = v.includes(o.value);
      else e.value = v;
    }
  };

  const nameOf = e => {
    const l = e.labels && e.labels[0];
    if (!l) return e.ariaLabel || e.placeholder || e.name;
    const c = l.cloneNode(true);
    for (const x of c.querySelectorAll("input,select,textarea,output,button,small")) x.remove();
    return c.textContent.trim().replace(/\s+/g, " ").replace(/:$/, "") || e.name;
  };
  // titleOf is what a set of boxes to tick is called.
  const titleOf = e => {
    const set = e.closest("fieldset"), box = (e.closest("label") || e).parentElement, before = box.previousElementSibling;
    const l = set && set.querySelector("legend") || before && !before.querySelector("input,select,textarea") && before.textContent.trim().length < 100 && before;
    return l ? l.textContent.trim() : e.name.replace(/[_-]+/g, " ").replace(/\[\]$/, "");
  };
  // answers are what a form holds, in words.
  const answers = form => {
    const out = [], seen = new Set();
    for (const e of [...form.elements].filter(isField)) {
      if (seen.has(e.name)) continue;
      const l = [...form.elements].filter(x => x.name === e.name && isField(x)), many = l.length > 1 && /radio|checkbox/.test(e.type);
      let name = nameOf(e), v;
      if (many || e.type === "radio") {
        name = titleOf(e);
        v = l.filter(x => x.checked).map(nameOf).join(", ");
      } else if (e.type === "checkbox") v = e.checked ? "yes" : "no";
      else if (e.tagName === "SELECT") v = [...e.selectedOptions].filter(o => o.value !== "").map(o => o.textContent.trim()).join(", ");
      else v = e.value.trim();
      seen.add(e.name);
      if (v !== "") out.push([name.replace(/\s*\*$/, ""), v]);
    }
    return out;
  };
  const said = (form, text) => {
    let p = form.querySelector("[data-said]");
    if (!p) { p = document.createElement("p"); p.dataset.said = ""; p.setAttribute("role", "status"); form.append(p); }
    p.textContent = text;
  };
  const send = async (form, title) => {
    const l = answers(form);
    for (const o of form.querySelectorAll("output[data-value]")) {
      const near = o.closest("label,.stat,p,tr,li"), n = near ? [...near.childNodes].filter(x => x !== o && !(x.contains && x.contains(o))).map(x => x.textContent).join(" ").trim().replace(/\s+/g, " ").replace(/:$/, "") : "";
      if (n && o.checkVisibility()) l.push([n, o.textContent]);
    }
    if (!l.length) return said(form, "There is nothing to send yet.");
    try {
      await glimmer.submit((title ? title + "\n\n" : "") + l.map(([k, v]) => "- " + k + ": " + (v.includes("\n") ? "\n  " + v.replace(/\n/g, "\n  ") : v)).join("\n"));
      said(form, "Sent to the chat.");
    } catch (e) { said(form, "It wasn't sent: " + e.message + "."); }
  };

  // keep is an object that lasts: change it, then call app.save(), which
  // draws again too.
  const kept = [];
  const keep = (start, draw, name = "kept" + (kept.length || "")) => {
    let from = {};
    try { from = JSON.parse(localStorage.getItem(name)) || {}; } catch {}
    const v = Array.isArray(start) ? Array.isArray(from) ? from : start : { ...start, ...from };
    kept.push([name, v, draw]);
    if (draw) ready(() => draw(v));
    return v;
  };
  const save = () => { for (const [n, v, draw] of kept) { localStorage.setItem(n, JSON.stringify(v)); if (draw) draw(v); } };
  const ready = fn => document.readyState === "loading" ? addEventListener("DOMContentLoaded", fn) : fn();
  const css = getComputedStyle(document.documentElement);
  window.app = Object.freeze({
    update, format, keep, save, values: scope,
    change(fn) { hooks.push(fn); ready(() => fn(scope)); },
    get colors() { const d = matchMedia("(prefers-color-scheme:dark)").matches; return d ? ["#8FA9F0", "#FF9B8C", "#E8B865", "#7FD1D8", "#9ED6A5", "#C7A2F2"] : ["#1F4FBF", "#C6402F", "#A87400", "#127C86", "#2F7D45", "#7447A8"]; },
  });

  // Chart.js draws in the colours and letters of the page.
  let chart;
  Object.defineProperty(window, "Chart", { configurable: true, get: () => chart, set(v) {
    chart = v;
    if (!v || !v.defaults) return;
    const dark = matchMedia("(prefers-color-scheme:dark)").matches;
    Object.assign(v.defaults, { color: dark ? "#E8ECEA" : "#1D2327", borderColor: dark ? "#3A4348" : "#DCE2E0", animation: matchMedia("(prefers-reduced-motion:reduce)").matches ? false : v.defaults.animation });
    Object.assign(v.defaults.font, { family: "Garamond, Georgia, serif", size: 15 });
    const paint = { id: "paint", beforeUpdate(c) { c.data.datasets.forEach((s, i) => { const l = app.colors, each = /pie|doughnut|polar/i.test(c.config.type); s.borderColor ??= each ? css.getPropertyValue("--bg") : l[i % l.length]; s.backgroundColor ??= each ? s.data.map((_, j) => l[j % l.length]) : l[i % l.length]; }); } };
    if (v.register) v.register(paint);
  } });

  addEventListener("input", e => { update(); if (keepable(e.target)) store(); });
  addEventListener("change", e => { update(); if (keepable(e.target)) store(); });
  addEventListener("reset", () => setTimeout(() => { update(); store(); }));
  addEventListener("submit", e => {
    if (e.defaultPrevented) return;
    e.preventDefault();
    if (e.target.dataset.send !== undefined) send(e.target, e.target.dataset.send);
  });
  addEventListener("click", e => {
    const b = e.target.closest && e.target.closest("button[type=reset],[data-reset]");
    if (!b || b.form) return;
    for (const f of $("[name]").filter(isField)) {
      if (/radio|checkbox/.test(f.type)) f.checked = f.defaultChecked;
      else if (f.options) for (const o of f.options) o.selected = o.defaultSelected;
      else f.value = f.defaultValue;
    }
    update(); store();
  });
  addEventListener("DOMContentLoaded", () => {
    for (const e of $("input,select,textarea")) if (!(e.labels && e.labels.length) && !e.ariaLabel && !e.hasAttribute("aria-labelledby") && !e.title) e.ariaLabel = e.placeholder || String(e.name || e.id || e.type).replace(/[_-]+/g, " ");
    for (const e of $("[type=range]")) {
      const near = e.closest("label") || e.parentElement;
      if (near.querySelector("output,[data-value],span[id],b[id],strong[id]") || e.id && document.querySelector('output[for="' + CSS.escape(e.id) + '"]')) continue;
      const box = document.createElement("span"), o = document.createElement("output");
      box.className = "slide"; o.ariaHidden = "true";
      e.replaceWith(box); box.append(e, o);
    }
    for (const t of $("table")) if (!t.closest(".scroll")) { const d = document.createElement("div"); d.className = "scroll"; t.replaceWith(d); d.append(t); }
    for (const m of $("meter,progress")) if (!m.ariaLabel && !(m.labels && m.labels.length)) m.ariaLabel = (m.previousElementSibling || m.parentElement).textContent.trim().slice(0, 80) || "How far";
    const wide = $(".scroll"), tab = () => { for (const d of wide) d.scrollWidth > d.clientWidth ? (d.tabIndex = 0, d.setAttribute("role", "group"), d.ariaLabel = "Table") : d.removeAttribute("tabindex"); };
    new ResizeObserver(tab).observe(document.body);
    restore();
    update();
  });
})();

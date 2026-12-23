// In the sandbox: the owner presses a part of the page to change it. Words are
// typed where they are; the look is changed from the bar above (touchbar.js),
// which also has the server write it into the source (chat/touch.go).
(() => {
  const tell = m => parent.postMessage({ canvasTouch: m }, "*"), svg = "http://www.w3.org/2000/svg", KEY = "data-touch-at";
  let el = null, box = null, open = null;
  const textsOf = e => [...e.childNodes].filter(n => n.nodeType === 3 && n.data.trim());
  const ours = e => e === box || e === open?.span;
  const place = () => {
    if (!el || !box) return;
    const b = el.getBoundingClientRect();
    Object.assign(box.style, { display: el.isConnected ? "block" : "none", left: b.left - 4 + "px", top: b.top - 4 + "px", width: b.width + 2 + "px", height: b.height + 2 + "px" });
  };
  const hex = c => { const x = document.createElement("canvas").getContext("2d", { willReadFrequently: true }); x.fillStyle = c; x.fillRect(0, 0, 1, 1); const [r, g, b, a] = x.getImageData(0, 0, 1, 1).data; return a ? "#" + [r, g, b].map(v => v.toString(16).padStart(2, "0")).join("") : ""; };
  const about = () => {
    const s = getComputedStyle(el), drawn = el.namespaceURI === svg, a = el.closest("a[href]");
    const steps = [];
    for (let e = el; e && e !== document.documentElement && steps.length < 6; e = e.parentElement) steps.unshift(e.localName + (e.id ? "#" + e.id : ""));
    tell({ at: +(el.getAttribute(KEY) ?? -1), tag: el.localName, drawn, words: textsOf(el).length, text: (el.textContent || "").trim().slice(0, 60), color: hex(drawn ? s.fill : s.color), back: hex(s.backgroundColor), size: parseFloat(s.fontSize), bold: s.fontWeight >= 600, italic: s.fontStyle === "italic", align: s.textAlign,
      box: { width: el.style.width, padding: el.style.padding || (s.padding === "0px" ? "" : s.padding), margin: el.style.margin, round: el.style.borderRadius || (s.borderRadius === "0px" ? "" : s.borderRadius) },
      link: a ? { at: +(a.getAttribute(KEY) ?? -1), to: a.getAttribute("href") } : null, html: steps.join(" > ") + "\n" + el.outerHTML.replace(/ (data-touch-at|tabindex)="[^"]*"/g, "").replace(/data:[^"')]{80,}/g, "(the picture itself)").replace(/\s+/g, " ").slice(0, 1500) });
  };
  const choose = e => {
    if (e === el) return about();
    el = e;
    place();
    about();
  };
  const shut = keep => {
    if (!open) return;
    const { span, host, nth, old } = open, now = span.textContent.replace(/\s+/g, " ").trim();
    open = null;
    const gone = !keep || now === old.trim().replace(/\s+/g, " ") || !now;
    const node = document.createTextNode(gone ? old : old.match(/^\s*/)[0] + now + old.match(/\s*$/)[0]);
    span.replaceWith(node);
    place();
    if (!gone) tell({ edit: { Do: "text", At: +(host.getAttribute(KEY) ?? -1), Nth: nth, Old: old, Text: now } });
  };
  // type lets the owner change one of an element's own texts.
  const type = (node, x, y) => {
    const host = node.parentElement, nth = textsOf(host).indexOf(node), old = node.data;
    if (nth < 0) return;
    if (host.namespaceURI === svg || host.closest("button, option, select, title")) return tell({ ask: { At: +(host.getAttribute(KEY) ?? -1), Nth: nth, Old: old } });
    const span = document.createElement("span");
    span.contentEditable = "plaintext-only";
    span.setAttribute("role", "textbox");
    span.setAttribute("aria-label", "The words");
    span.style.cssText = "outline:none;min-width:1ch;white-space:pre-wrap;user-select:text;-webkit-user-select:text;cursor:text";
    span.textContent = old.replace(/\s+/g, " ").trim();
    node.replaceWith(span);
    open = { span, host, nth, old };
    span.focus();
    const at = x !== undefined && document.caretPositionFromPoint?.(x, y), s = getSelection();
    if (at && span.contains(at.offsetNode)) s.collapse(at.offsetNode, at.offset);
    else { s.selectAllChildren(span); s.collapseToEnd(); }
    span.onblur = () => shut(true);
  };
  const stop = e => { if (open?.span.contains(e.target)) return false; e.preventDefault(); e.stopImmediatePropagation(); return true; };
  const press = e => {
    if (!stop(e)) return;
    if (!e.detail && document.activeElement !== document.body) return choose(document.activeElement);
    shut(true);
    const at = document.caretPositionFromPoint?.(e.clientX, e.clientY)?.offsetNode, hit = document.elementFromPoint(e.clientX, e.clientY);
    if (!hit || hit === document.documentElement || ours(hit)) return;
    choose(hit);
    const own = textsOf(hit), on = n => {
      const r = document.createRange();
      r.selectNodeContents(n);
      return [...r.getClientRects()].some(b => e.clientX >= b.left - 2 && e.clientX <= b.right + 2 && e.clientY >= b.top - 2 && e.clientY <= b.bottom + 2);
    };
    const node = own.length === 1 ? own[0] : own.find(n => n === at && on(n));
    if (node) type(node, e.clientX, e.clientY);
  };
  addEventListener("click", press, true);
  for (const n of ["pointerdown", "mousedown", "pointerup", "mouseup", "submit", "dblclick", "touchstart", "change", "input"]) addEventListener(n, stop, { capture: true, passive: false });
  addEventListener("keydown", e => {
    if (e.key === "Tab" && !open) return;
    if (open) {
      e.stopImmediatePropagation();
      if (e.key !== "Enter" && e.key !== "Escape") return;
      e.preventDefault();
      const host = open.host;
      shut(e.key === "Enter");
      host.focus?.();
      return;
    }
    e.stopImmediatePropagation();
    if ((e.key === "Enter" || e.key === " ") && el) { e.preventDefault(); const t = textsOf(el)[0]; if (t) type(t); }
    if (e.key === "ArrowUp" && el?.parentElement && el.parentElement !== document.documentElement) { e.preventDefault(); choose(el.parentElement); }
  }, true);
  addEventListener("focusin", e => { if (!open && e.target.nodeType === 1 && e.target !== document.body) choose(e.target); }, true);
  for (const n of ["scroll", "resize"]) addEventListener(n, place, true);
  let due = 0;
  addEventListener("scroll", () => { due ||= setTimeout(() => { due = 0; tell({ down: scrollY }); }, 100); });
  const begin = () => {
    box = document.createElement("div");
    box.setAttribute("aria-hidden", "true");
    box.style.cssText = "position:fixed;z-index:2147483647;pointer-events:none;display:none;border:2px solid #2F5BEA;border-radius:4px;box-shadow:0 0 0 1px #fff";
    document.body.append(box);
    const reach = () => { for (const e of document.body.querySelectorAll("*")) if (textsOf(e).length && e.tabIndex < 0 && !/^(script|style)$/.test(e.localName)) e.tabIndex = 0; };
    reach();
    setTimeout(reach, 1000);
    const s = document.createElement("style");
    s.textContent = "[data-touch-at]:hover{outline:1px dashed #2F5BEA;outline-offset:2px}";
    document.head.append(s);
    tell({ ready: true });
  };
  if (document.readyState === "complete") begin();
  else addEventListener("load", begin);
  addEventListener("message", e => {
    const d = e.source === parent && e.data?.canvasTouch;
    if (!d) return;
    e.stopImmediatePropagation();
    if (d.shut) shut(true);
    if (d.scroll) scrollTo(0, d.scroll);
    if (d.style && el) { for (const [k, v] of Object.entries(d.style)) { if (k === "background-color") el.style.removeProperty("background"); el.style.setProperty(k, v); } place(); about(); }
  });
})();

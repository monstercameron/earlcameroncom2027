// The bar above a page that the owner changes in place. The page itself runs
// in its sandbox (touch.js); what it says is checked again on the server.
(() => {
  const c = CONFIG, tools = document.querySelector("[data-tools-row]"), hint = document.querySelector("[data-hint]");
  const f = () => document.querySelector("main iframe"), to = m => f().contentWindow.postMessage({ canvasTouch: m }, "*");
  const get = k => tools.querySelector('[data-do="' + k + '"]');
  let at = null, down = 0;
  const marks = () => {
    const fixed = !at || at.at < 0;
    for (const k of ["color", "back", "smaller", "larger", "bold", "italic", "align", "space", "copy", "remove"]) get(k).disabled = fixed;
    get("back").disabled ||= at?.drawn;
    get("space").disabled ||= at?.drawn;
    get("picture").disabled = fixed || !/^(img|image)$/.test(at.tag);
    get("link").disabled = !at?.link || at.link.at < 0;
    get("ask").disabled = !at;
    if (!at) return;
    get("color").value = at.color || "#000000";
    get("back").value = at.back || "#ffffff";
    get("bold").setAttribute("aria-pressed", !!at.bold);
    get("italic").setAttribute("aria-pressed", !!at.italic);
    get("align").value = { left: "left", start: "left", center: "center", right: "right", end: "right" }[at.align] || "";
    hint.textContent = at.at < 0 ? "A program in the page makes this. You can change its words; ask Glimmer for the rest." : at.words ? "Press words to type in them. Enter keeps the change, Escape drops it." : "This part has no words of its own. The up arrow chooses what is around it.";
  };
  const again = () => { at = null; marks(); f().src = c.page; };
  const ed = editor(c.at + "/touch", tools, again, c.shown, c.text);
  const look = style => {
    if (!at || at.at < 0) return;
    to({ style });
    ed.post({ Do: "style", At: at.at, Tag: at.tag, Style: style });
  };
  const size = v => { v = v.trim().toLowerCase(); return /^\d+(\.\d+)?$/.test(v) ? v + "px" : v; };
  const change = async was => {
    const v = await ed.ask("Size and space", [{ name: "width", label: "Width (300, 50% or auto)", value: was.width }, { name: "padding", label: "Space inside", value: was.padding }, { name: "margin", label: "Space around", value: was.margin }, { name: "round", label: "Round corners", value: was.round }], "Change");
    if (!v) return;
    const style = {};
    for (const [k, prop] of [["width", "width"], ["padding", "padding"], ["margin", "margin"], ["round", "border-radius"]]) if (v[k].trim() !== was[k]) style[prop] = size(v[k]);
    if (style.width) style["max-width"] = "100%";
    if (Object.keys(style).length) look(style);
  };
  const picture = () => {
    const i = document.createElement("input"), { at: n, tag } = at, h = ed.hold();
    i.type = "file";
    i.accept = "image/*";
    i.oncancel = h.free;
    i.onchange = async () => {
      if (!i.files[0]) return h.free();
      ed.said.textContent = "Sending the picture…";
      const r = await fetch(c.at + "/picture?name=" + encodeURIComponent(i.files[0].name), { method: "POST", body: i.files[0] }).then(r => r.json(), () => ({ error: "no connection" }));
      if (r.error) ed.said.textContent = "Not saved: " + r.error;
      else await ed.post({ Do: "picture", At: n, Tag: tag, Text: r.id }, undefined, h.at);
      h.free();
    };
    i.click();
  };
  addEventListener("message", async e => {
    const m = e.source === f().contentWindow && e.data?.canvasTouch;
    if (!m) return;
    if (m.edit) ed.post({ Do: "text", At: +m.edit.At, Nth: +m.edit.Nth, Old: String(m.edit.Old), Text: String(m.edit.Text) });
    else if (m.ask) {
      const v = await ed.ask("Change the words", [{ name: "text", label: "Words", value: String(m.ask.Old).trim() }], "Change");
      if (v?.text?.trim() && v.text.trim() !== String(m.ask.Old).trim()) { await ed.post({ Do: "text", At: +m.ask.At, Nth: +m.ask.Nth, Old: String(m.ask.Old), Text: v.text }); again(); }
    } else if (m.ready) to({ scroll: down });
    else if ("down" in m) down = +m.down || 0;
    else { at = m; marks(); }
  });
  // A colour is chosen in a window that sends every one passed over.
  for (const [k, prop] of [["color", () => at.drawn ? "fill" : "color"], ["back", () => "background-color"]]) {
    get(k).addEventListener("input", e => { if (at) to({ style: { [prop()]: e.target.value } }); });
    get(k).addEventListener("change", e => look({ [prop()]: e.target.value }));
  }
  get("align").addEventListener("change", e => look({ "text-align": e.target.value }));
  tools.addEventListener("click", async e => {
    const k = e.target.closest("button")?.dataset.do;
    if (!k) return;
    to({ shut: true });
    const s = at && Math.round(at.size);
    switch (k) {
      case "smaller": return look({ "font-size": Math.max(6, Math.round(Math.min(s - 1, s / 1.12))) + "px" });
      case "larger": return look({ "font-size": Math.min(400, Math.round(Math.max(s + 1, s * 1.12))) + "px" });
      case "bold": return look({ "font-weight": at.bold ? "400" : "700" });
      case "italic": return look({ "font-style": at.italic ? "normal" : "italic" });
      case "link": {
        const l = at.link, v = await ed.ask("Where the link goes", [{ name: "to", label: "Address", value: l.to }], "Change");
        if (v?.to?.trim() && v.to !== l.to) ed.post({ Do: "link", At: l.at, Text: v.to });
        return;
      }
      case "space": return change(at.box);
      case "picture": return picture();
      case "copy": case "remove": {
        const it = { Do: k, At: at.at, Tag: at.tag };
        at = null; // the numbers are others after this
        marks();
        return ed.post(it);
      }
      case "ask": return parent !== window && parent.postMessage({ canvasFrom: c.id, pointed: at.html }, location.origin);
      case "undo": return ed.undo();
      case "redo": return ed.redo();
    }
  });
  marks();
})();

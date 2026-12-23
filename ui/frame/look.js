// The chat can point at a part of the page, and ask for a picture of it.
(() => {
  const tell = m => parent.postMessage(m, "*");
  // Pointing: what is under the pointer, or has the focus, gets a frame. A
  // press or Enter picks it, the up arrow widens it, Escape gives up.
  let at = null, mark = null;
  const steps = el => {
    const out = [];
    for (let e = el; e && e !== document.documentElement && out.length < 6; e = e.parentElement) {
      const same = e.parentElement ? [...e.parentElement.children].filter(x => x.localName === e.localName) : [];
      out.unshift(e.localName + (e.id ? "#" + e.id : same.length > 1 ? ":nth-of-type(" + (same.indexOf(e) + 1) + ")" : ""));
      if (e.id) break;
    }
    return out.join(" > ");
  };
  const frame = el => {
    at = el;
    const b = el.getBoundingClientRect();
    Object.assign(mark.style, { left: b.left - 3 + "px", top: b.top - 3 + "px", width: b.width + "px", height: b.height + "px" });
  };
  const has = el => el && el.nodeType === 1 && el !== document.documentElement && el !== mark;
  const stop = e => { e.preventDefault(); e.stopImmediatePropagation(); };
  const over = e => { const el = document.elementFromPoint(e.clientX, e.clientY); if (has(el)) frame(el); };
  const pick = e => {
    stop(e);
    if (e.type === "click" && e.detail) over(e);
    const el = at;
    point(false);
    if (el) tell({ canvasPointed: steps(el) + "\n" + el.outerHTML.replace(/\s+/g, " ").slice(0, 1500) });
  };
  const key = e => {
    if (e.key === "Escape") { stop(e); point(false); tell({ canvasPointed: "" }); }
    if (e.key === "Enter" || e.key === " ") pick(e);
    if (e.key === "ArrowUp" && at && has(at.parentElement)) { stop(e); frame(at.parentElement); }
  };
  const focus = e => { if (has(e.target)) frame(e.target); };
  const on = [["pointermove", over], ["pointerdown", e => { stop(e); over(e); }], ["pointerup", stop], ["mousedown", stop], ["mouseup", stop], ["click", pick], ["keydown", key], ["focusin", focus]];
  const point = yes => {
    if (yes === !!mark) return;
    for (const [name, fn] of on) (yes ? addEventListener : removeEventListener)(name, fn, true);
    if (!yes) { mark.remove(); mark = at = null; return; }
    mark = document.createElement("div");
    mark.setAttribute("aria-hidden", "true");
    mark.style.cssText = "position:fixed;z-index:2147483647;pointer-events:none;border:3px solid #2F5BEA;border-radius:4px;background:#2F5BEA22;left:-9px;top:-9px";
    document.body.append(mark);
    const first = document.querySelector("body a[href], body button, body input, body select, body textarea, body [tabindex]");
    if (first) first.focus();
    else frame(document.body);
  };

  const snap = SNAP;
  // A video of what the page draws on its largest canvas, or "" if it draws
  // on none.
  const record = secs => new Promise((done, no) => {
    const c = [...document.querySelectorAll("canvas")].sort((a, b) => b.clientWidth * b.clientHeight - a.clientWidth * a.clientHeight)[0];
    if (!c || c.clientWidth * c.clientHeight < innerWidth * innerHeight / 5) return done("");
    const type = ["video/mp4", "video/webm;codecs=vp9", "video/webm"].find(t => MediaRecorder.isTypeSupported(t)), r = new MediaRecorder(c.captureStream(30), { mimeType: type, videoBitsPerSecond: 8e6 }), parts = [];
    r.ondataavailable = e => parts.push(e.data);
    r.onerror = no;
    r.onstop = () => done(new Blob(parts, { type: type.split(";")[0] }));
    r.start();
    setTimeout(() => r.stop(), secs * 1000);
  });
  addEventListener("message", e => {
    const d = e.source === parent && e.data && e.data.canvasDo;
    if (!d) return;
    e.stopImmediatePropagation();
    if ("point" in d) point(!!d.point);
    if (d.record) record(Math.min(600, Number(d.record) || 10)).then(b => tell({ canvasClip: b }), () => tell({ canvasClip: "" }));
    if (d.snap) snap().then(s => tell({ canvasSnap: s }), e => tell({ canvasSnap: "error: " + e.message }));
  });
})();

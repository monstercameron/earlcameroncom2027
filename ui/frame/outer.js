// The page around a canvas's sandbox. It hands the page inside what it saved
// last time and keeps what it saves next, on the server for the owner and in
// the browser for everyone else; runs its queries; asks before it opens a
// link or uses a connector; and passes its errors and height on to the chat.
// A frame takes its name only when it is made, so the one in the HTML is
// swapped for a copy. Around a connector's own page, host.js comes first.
(() => {
  const c = CONFIG, was = document.querySelector("iframe"), f = was.cloneNode(), k = "canvas:" + c.id, refused = new Set();
  let v = "", t = 0, sent = 0, saved = c.state, tall = 0, before = Promise.resolve();
  if (!c.owner) try { saved = localStorage.getItem(k); } catch {}
  f.name = JSON.stringify({ saved: saved || "{}", owner: c.owner, ...c.start });
  const at = c.at || "/canvas/" + c.id;
  const reply = (n, m) => f.contentWindow.postMessage({ canvasRows: { n, ...m } }, "*");
  // Lockdown was turned on in another page of this browser.
  if (c.owner) new BroadcastChannel("ec-lockdown").addEventListener("message", () => f.contentWindow.postMessage({ canvasHere: true }, "*"));
  const answer = async (n, url, body) => {
    try {
      const r = await fetch(url, { method: "POST", body });
      const out = await r.json();
      reply(n, r.ok ? { out } : { error: out.error || "it didn't work" });
    } catch { reply(n, { error: "the server can't be reached" }); }
  };
  const save = () => {
    clearTimeout(t);
    t = 0;
    fetch(at + "/state", { method: "POST", body: v, keepalive: v.length < 60000 }).catch(() => {});
  };
  const pass = m => { if (parent !== window) parent.postMessage({ canvasFrom: c.id, ...m }, location.origin); };
  // ask shows a dialog and gives back the button that was pressed, or "". A
  // frame in a reply is made tall enough for it meanwhile.
  const ask = (parts, buttons) => new Promise(done => {
    const d = document.createElement("dialog"), p = document.createElement("p");
    let out = "";
    p.append(...parts);
    d.append(p);
    for (const [value, label, href] of buttons) {
      const b = document.createElement(href ? "a" : "button");
      b.textContent = label;
      if (href) { b.href = href; b.target = "_blank"; b.rel = "noopener noreferrer"; } else b.type = "button";
      b.onclick = () => { out = value; setTimeout(() => d.close()); };
      d.append(b, " ");
    }
    d.onclose = () => { d.remove(); pass({ height: tall || 60 }); done(out); };
    document.body.append(d);
    d.showModal();
    pass({ height: Math.max(tall, d.offsetHeight + 40) });
  });
  const strong = s => Object.assign(document.createElement("strong"), { textContent: s });
  const link = async raw => {
    let u;
    try { u = new URL(raw); } catch { return false; }
    if (!/^(https?|mailto):$/.test(u.protocol) || document.querySelector("dialog")) return false;
    return !!await ask(["This page wants to open ", strong(u.href)], [["yes", "Open it", u.href], ["", "Stay here"]]);
  };
  // use calls a tool of a connector. The server says when the owner has to
  // agree first; a no holds until the page is loaded again.
  const use = async (tool, args) => {
    const call = async ok => {
      const r = await fetch(at + "/tool", { method: "POST", body: JSON.stringify({ tool, args: args || {}, ok }) }).catch(() => null);
      if (!r) throw new Error("the server can't be reached");
      return r.json().catch(() => ({ error: "it didn't work" }));
    };
    let out = await call("");
    if (out.ask) {
      const q = out.ask, turn = before.then(async () => {
        if (refused.has(tool)) return "";
        const what = document.createElement("pre");
        what.textContent = Object.entries(q.args || {}).map(([k, v]) => k + ": " + (typeof v === "string" ? v : JSON.stringify(v))).join("\n").slice(0, 3000);
        return ask(["This page wants to use ", strong(q.title), " from ", strong(q.connector), what.textContent ? ":" : ".", what], [["once", "Allow once"], ["always", "Always allow"], ["", "Don't allow"]]);
      });
      before = turn;
      const ok = await turn;
      if (!ok) { refused.add(tool); throw new Error("the owner said no"); }
      out = await call(ok);
    }
    if (!out.out) throw new Error(out.error || "it didn't work");
    return out.out;
  };
  // book does what the page asks of the owner's notebook, once they agreed.
  // Several calls at once lead to one question. "always" is said only once,
  // as the server remembers it and may forget it when the page is rewritten;
  // "once" is for what is in the frame now, which may load something newer.
  let leave = "", asking = null, asked = 0, state = 0, watch = 0, loads = 0;
  f.addEventListener("load", () => { if (loads++ && leave !== "no") leave = ""; });
  const book = async (what, args) => {
    const call = async () => {
      if (leave === "no") throw new Error("the owner said no");
      const ok = leave, r = await fetch(at + "/notebook", { method: "POST", body: JSON.stringify({ do: what, args, ok }) }).catch(() => null);
      if (!r) throw new Error("the server can't be reached");
      if (ok === "always" && r.ok && leave === ok) leave = "";
      return r.json().catch(() => ({ error: "it didn't work" }));
    };
    const turn = asked;
    let out = await call();
    if (out.ask) {
      if (what === "state") throw new Error("the owner hasn't agreed");
      if (turn === asked) await (asking ||= before = before.then(() => ask(["This applet wants to read and change ", strong("your notebook"), ": the to-dos, plans, notes, journal, trips and people in it."], [["once", "Allow this time"], ["always", "Always allow"], ["", "Don't allow"]])).then(v => { leave = v || "no"; asked++; asking = null; }));
      out = await call();
    }
    if (out.error || !("out" in out)) throw new Error(out.error || "it didn't work");
    if (what !== "state" && watch && !state) await look(); // what is newer than this is news
    return out.out;
  };
  // look tells the page when the notebook has changed.
  const look = async () => {
    if (document.hidden || leave === "no") return;
    const now = await book("state", {}).catch(() => 0);
    if (now && state && now !== state) f.contentWindow.postMessage({ canvasBookChanged: true }, "*");
    state = now || state;
  };
  // submit sends the chat a message, as if the owner had written it. Only on
  // a press inside the page: one just before in the chat counts as activation
  // too, so the page must also have the focus.
  const submit = text => {
    const on = navigator.userActivation, now = Date.now();
    if (!c.owner || parent === window) return "this works in the chat it was made in";
    if (on && !on.isActive || document.activeElement !== f || !document.hasFocus() || now - sent < 1500) return "press a button to send it";
    sent = now;
    pass({ submit: String(text) });
    return "";
  };
  const size = h => { tall = Number(h); if (!document.querySelector("dialog")) pass({ height: tall }); };
  const heard = c.start && host(c, f, { at, link, use, submit, size });
  // keep saves the page as a picture, or some of it as a video. What
  // isn't drawn on a canvas is recorded from the screen, if the owner agrees.
  let snapped = null, clipped = null;
  const answerTo = (what, set, ms) => new Promise(done => { set(done); f.contentWindow.postMessage({ canvasDo: what }, "*"); setTimeout(() => done(null), ms); });
  const give = (url, ext) => { const a = document.createElement("a"); a.href = url; a.download = document.title + ext; document.body.append(a); a.click(); a.remove(); };
  const long = n => n < 60 ? n + " seconds" : n === 60 ? "a minute" : n / 60 + " minutes";
  const screen = async secs => {
    if (!navigator.mediaDevices?.getDisplayMedia) throw new Error("This browser can't record the page.");
    const s = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: 30 }, audio: false, preferCurrentTab: true }), t = s.getVideoTracks()[0];
    if (t.cropTo && window.CropTarget) await t.cropTo(await CropTarget.fromElement(f)).catch(() => {});
    const type = ["video/mp4", "video/webm;codecs=vp9", "video/webm"].find(k => MediaRecorder.isTypeSupported(k)), r = new MediaRecorder(s, { mimeType: type, videoBitsPerSecond: 8e6 }), parts = [];
    pass({ say: "Recording for " + long(secs) + "…" });
    return new Promise(done => {
      r.ondataavailable = e => parts.push(e.data);
      r.onstop = () => { t.stop(); done(new Blob(parts, { type: type.split(";")[0] })); };
      t.onended = () => r.state !== "inactive" && r.stop();
      r.start();
      setTimeout(() => r.state !== "inactive" && r.stop(), secs * 1000);
    });
  };
  const keep = async as => {
    try {
      if (as === "png") {
        const s = await answerTo({ snap: true }, d => { snapped = d; }, 15000);
        if (!/^data:image/.test(s || "")) throw new Error("The page couldn't be drawn as a picture.");
        give(s, ".png");
        return pass({ say: "Saved as a picture." });
      }
      const [, n, again] = as.split(":"), secs = Math.min(600, Number(n) || 10);
      if (again) await new Promise(done => { f.onload = () => { f.onload = null; setTimeout(done, 150); }; f.src = f.src; });
      pass({ say: "Recording for " + long(secs) + "…" });
      const quick = await answerTo({ record: secs }, d => { clipped = d; }, secs * 1000 + 15000), b = quick instanceof Blob ? quick : await screen(secs);
      const url = URL.createObjectURL(b);
      give(url, /mp4/.test(b.type) ? ".mp4" : ".webm");
      setTimeout(() => URL.revokeObjectURL(url), 60000);
      pass({ say: "Saved as a video." });
    } catch (e) { pass({ say: e.name === "NotAllowedError" ? "Nothing was recorded." : e.message || "It couldn't be saved." }); }
  };
  addEventListener("message", e => {
    if (e.source === parent && parent !== window && e.origin === location.origin && e.data?.canvasDo?.save) return keep(e.data.canvasDo.save);
    if (e.source === parent && parent !== window && e.origin === location.origin && e.data && e.data.canvasDo) return f.contentWindow.postMessage(e.data, "*"); // the chat
    if (e.source !== f.contentWindow || !e.data) return;
    if (heard && e.data.jsonrpc) return heard(e.data);
    const { canvasQuery: q, canvasAsk: a, canvasTool: o, canvasBook: b, canvasLink: l, canvasError: err, canvasHeight: h, canvasSend: s, canvasSubmit: m, canvas: d } = e.data;
    if (heard && (q || a || o || b)) return reply((q || a || o || b).n, { error: "this page can't do that" });
    if (q && typeof q.values === "string") return answer(q.n, c.db, '{"query":' + JSON.stringify(q.query) + ',"values":' + q.values + "}");
    if (a) return answer(a.n, at + "/ask", JSON.stringify({ prompt: a.prompt, system: a.system }));
    const parseArgs = raw => { try { return JSON.parse(raw); } catch { return null; } };
    if (o && typeof o.args === "string") {
      const args = parseArgs(o.args);
      if (args === null || typeof args !== "object") return reply(o.n, { error: "invalid arguments" });
      return use(String(o.tool), args).then(out => reply(o.n, { out }), e => reply(o.n, { error: e.message }));
    }
    if (b && typeof b.args === "string") {
      const args = parseArgs(b.args);
      if (args === null || typeof args !== "object") return reply(b.n, { error: "invalid arguments" });
      return book(String(b.what), args).then(out => reply(b.n, { out }), e => reply(b.n, { error: e.message }));
    }
    if (e.data.canvasBookWatch) { if (c.owner && !heard && !watch) { watch = setInterval(look, 3000); look(); document.addEventListener("visibilitychange", look); } return; }
    if (m) {
      const no = submit(m.text);
      return reply(m.n, no ? { error: no } : { out: true });
    }
    if (l) return link(l);
    if (typeof e.data.canvasPointed === "string") return pass({ pointed: e.data.canvasPointed });
    if (typeof e.data.canvasSnap === "string") return snapped ? (snapped(e.data.canvasSnap), snapped = null) : pass({ snap: e.data.canvasSnap });
    if ("canvasClip" in e.data) return clipped?.(e.data.canvasClip);
    if (err) return pass({ error: String(err) });
    if (h > 0) return c.sized || size(h);
    if (s) return pass({ send: String(s) });
    if (typeof d !== "string" || d.length >= 1 << 20) return;
    v = d;
    if (c.owner) { if (!t) t = setTimeout(save, 500); } else try { localStorage.setItem(k, v); } catch {}
  });
  addEventListener("pagehide", () => { if (t) save(); });
  f.src = c.page;
  was.replaceWith(f);
})();

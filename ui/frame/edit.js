// What the pages where the owner edits a document share: asking the server
// for a change, undoing it, and small questions.
// Changes from elsewhere are put together with these: at stands for the text
// that is on screen, and me for this editor. A change goes with the at of
// when it was made, since rows can move before its turn comes. take shows a
// new text; if it can't now it returns false, and at stays what it was.
const editor = (url, tools, take, at, text) => {
  const name = () => Math.random().toString(36).slice(2) + Date.now().toString(36), me = name();
  const to = () => url + "?by=" + me + "&at=" + encodeURIComponent(at || "");
  if (parent !== window) parent.postMessage({ editor: me }, location.origin);
  const said = document.querySelector("[data-said]");
  const waiting = []; // changes that aren't saved yet, in order
  const texts = new Map([[at, text]]); // what each at stands for
  let busy = false, sent = false, undo = [], redo = [], kept = true, fresh = "", wrong = "";
  // hold keeps what is on screen now known until free is called, for a change
  // that takes a while to make; idle waits until nothing is in line.
  const held = [], idles = [];
  const hold = () => { const a = at; held.push(a); return { at: a, free: () => { const i = held.indexOf(a); if (i >= 0) held.splice(i, 1); keep(); } }; };
  const idle = () => waiting.length || busy ? new Promise(done => idles.push(done)) : Promise.resolve();
  // What waits is also kept in the browser, for when this is closed before the
  // server can be reached. It can be sent twice: the server knows the ids.
  const box = "edits " + url + " ", store = f => { try { return f(localStorage); } catch { return undefined; } };
  const keep = () => {
    const l = waiting.filter(w => typeof w.edit !== "function");
    kept = !!store(s => {
      if (l.length) s.setItem(box + me, JSON.stringify({ texts: [...new Set(l.map(w => w.at))].map(a => [a, texts.get(a)]), list: l.map(w => ({ id: w.id, at: w.at, edit: w.edit })) }));
      else s.removeItem(box + me);
      return true;
    }) || !l.length;
    if (!kept) store(s => s.removeItem(box + me));
    for (const a of texts.keys()) if (a !== at && !held.includes(a) && !l.some(w => w.at === a)) texts.delete(a);
  };
  const steps = () => {
    for (const [k, l] of [["undo", undo], ["redo", redo]]) { const b = tools.querySelector('[data-do="' + k + '"]'); if (b) b.disabled = !l.length; }
  };
  // post sends a change, given as an object or made when its turn comes.
  // It stays in line, and is tried again, until the server has it.
  const post = (edit, then, from) => new Promise(done => {
    waiting.push({ edit, then, done, at: from || at, id: name() });
    keep();
    if (!busy) run();
  });
  const pack = (it, base) => ({ ID: it.id, At: it.at, Edit: it.edit, ...(base === undefined ? {} : { Base: base }) });
  const later = ms => new Promise(r => { const t = setTimeout(r, ms); addEventListener("online", () => { clearTimeout(t); r(); }, { once: true }); });
  const run = async () => {
    busy = true;
    for (let tries = 0; waiting.length;) {
      const it = waiting[0];
      if (!tries) said.textContent = "Saving…";
      if (typeof it.edit === "function") { it.edit = it.edit(); it.at = at; keep(); }
      let out;
      try {
        sent = true;
        const send = base => { const body = JSON.stringify({ Queue: [pack(it, base)] }); return fetch(to(), { method: "POST", body, keepalive: body.length < 60000 }); };
        let r = await send();
        if (r.status === 409 && texts.get(it.at) !== undefined) r = await send(texts.get(it.at));
        out = await r.json();
        if (r.status === 409) out = { error: "the document has changed too much meanwhile. Load the page again" };
        else if (!r.ok && r.status !== 400 && r.status !== 404) throw new Error(r.status === 403 ? "you aren't signed in" : r.status === 423 ? "its chat is locked again" : "");
      } catch (e) {
        sent = false;
        said.textContent = "Not saved yet" + (e.message && e.name === "Error" ? ", " + e.message : "") + ". It is kept here and tried again.";
        await later(Math.min(1000 * 2 ** tries++, 20000));
        continue;
      }
      sent = false;
      tries = 0;
      waiting.shift();
      const was = at;
      if (out.at) texts.set(at = out.at, out.text);
      if (out.error) wrong = "Not saved: " + out.error;
      else {
        if (it.then || out.was !== out.text) (it.then || (v => { undo.push(v); if (undo.length > 100) undo.shift(); redo = []; }))({ was: out.was, now: out.text });
        said.textContent = out.joined ? "Saved, together with what changed elsewhere" : "Saved";
        if (parent !== window) parent.postMessage({ saved: out.n, text: out.text }, location.origin); // the chat keeps up
      }
      // While more changes wait, the page stays as it is: they were made to
      // what it shows.
      fresh = out.html || fresh;
      if (waiting.length) at = was;
      else if (fresh) {
        if (take(fresh, out) === false) at = was;
        fresh = "";
      }
      if (!waiting.length && wrong) { said.textContent = wrong; wrong = ""; }
      keep();
      steps();
      it.done();
    }
    busy = false;
    idles.splice(0).forEach(done => done());
  };
  addEventListener("beforeunload", e => { if (waiting.length && !sent && !kept) e.preventDefault(); });
  addEventListener("pagehide", () => {
    document.activeElement?.blur?.(); // which saves what is being typed
    const l = waiting.slice(sent ? 1 : 0).filter(w => typeof w.edit !== "function" || (w.edit = w.edit()));
    if (l.length) fetch(to(), { method: "POST", body: JSON.stringify({ Queue: l.map(w => pack(w)) }), keepalive: true }).then(r => r.ok && store(s => s.removeItem(box + me)), () => {});
  });
  // What an earlier visit couldn't save comes first.
  store(s => {
    for (const k of Object.keys(s).filter(k => k.startsWith(box))) {
      const was = JSON.parse(s.getItem(k));
      s.removeItem(k);
      for (const [a, t] of was.texts) if (!texts.has(a)) texts.set(a, t);
      for (const w of was.list) waiting.push({ ...w, done: () => {} });
    }
    return true;
  });
  if (waiting.length) { keep(); setTimeout(() => busy || run()); }
  const step = (from, to) => {
    let any = 0;
    return post(() => (any = from().length) ? { Do: "restore", Text: from().at(-1).was, Now: from().at(-1).now } : { Do: "all" }, v => { if (any) { from().pop(); to().push(v); } });
  };
  steps();

  // ask puts a few questions in a dialog, and gives the answers by name, or
  // null.
  const ask = (title, fields, yes) => new Promise(done => {
    const d = document.createElement("dialog"), f = document.createElement("form"), p = document.createElement("p"), row = document.createElement("div");
    f.method = "dialog";
    p.id = "ask";
    p.textContent = title;
    d.setAttribute("aria-labelledby", "ask");
    f.append(p);
    for (const x of fields) {
      const l = document.createElement("label"), i = document.createElement(x.options ? "select" : x.rows ? "textarea" : "input");
      l.append(x.label, i);
      x.options?.forEach(([v, t]) => i.add(new Option(t, v)));
      if (x.rows) i.rows = x.rows;
      i.name = x.name;
      if (x.value) i.value = x.value;
      f.append(l);
    }
    for (const [t, v] of [[yes, "yes"], ["Cancel", ""]]) {
      const b = document.createElement("button");
      b.textContent = t;
      b.value = v;
      row.append(b, " ");
    }
    f.append(row);
    d.append(f);
    document.body.append(d);
    d.onclose = () => { const v = Object.fromEntries(new FormData(f)); d.remove(); done(d.returnValue === "yes" ? v : null); };
    d.showModal();
  });
  return { post, ask, said, hold, idle, me, at: () => encodeURIComponent(at || ""), waiting: () => waiting.length > 0, undo: () => step(() => undo, () => redo), redo: () => step(() => redo, () => undo) };
};

// "Ask Glimmer" on a canvas's own page: what the owner writes goes to the
// chat that the canvas belongs to, and the page shows what comes of it.
(() => {
  const c = CONFIG, at = "/canvas/" + c.id + "/change", b = document.querySelector("[data-asks]"), said = document.querySelector("[data-asked]"), k = "asked:" + c.id;
  const nap = ms => new Promise(done => setTimeout(done, ms));
  const kept = (what, v) => { try { if (v === undefined) { const s = sessionStorage.getItem(k + what); sessionStorage.removeItem(k + what); return s; } sessionStorage.setItem(k + what, v); } catch { return null; } };
  let hold = 0;
  const tell = (s, ms = 0) => { if (ms || Date.now() > hold) said.textContent = s; if (ms) hold = Date.now() + ms; };
  const typing = () => document.querySelector("dialog[open]") || document.activeElement?.matches("input,textarea,select,[contenteditable]");
  // follow waits for the answer. A canvas that has changed is loaded again,
  // once the owner isn't in the middle of something.
  const follow = async v => {
    b.disabled = true;
    kept("?", v);
    for (let calm = 0; ;) {
      await nap(1000);
      const got = await fetch(at).catch(() => null);
      if (!got || got.status > 499) { tell("The server can't be reached. Trying again…"); continue; }
      const r = await got.json().catch(() => ({}));
      if (!got.ok) { // locked, deleted, or signed out: waiting doesn't help
        kept("?");
        b.disabled = false;
        return tell(r.error || "You're signed out. Sign in again to see the answer in the chat.", 1);
      }
      if (r.busy) { calm = 0; tell(r.asks ? "Glimmer has a question for you in the chat." : "Glimmer is working on it…"); continue; }
      if (++calm < 2) continue; // a message that waited may be about to go
      kept("?");
      b.disabled = false;
      tell(r.reply ? "Glimmer: " + r.reply : "Done.");
      if (r.v <= v) return;
      while (typing()) await nap(300);
      kept("!", r.reply || "It has changed.");
      return location.reload();
    }
  };
  const ask = async about => {
    const d = document.createElement("dialog"), f = document.createElement("form"), p = document.createElement("p"), l = document.createElement("label"), i = document.createElement("textarea"), row = document.createElement("div");
    f.method = "dialog";
    p.id = "asks";
    p.textContent = about ? "About " + (/^(Slide|Cells|Row|Column|An? |\d+ )/.test(about) ? about.split("\n")[0] : "“" + about.slice(0, 120) + (about.length > 120 ? "…" : "") + "”") : "Ask Glimmer for a change, or anything about this";
    d.setAttribute("aria-labelledby", "asks");
    i.rows = 4;
    i.required = true;
    i.maxLength = 20000;
    i.onkeydown = e => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); f.requestSubmit(row.firstChild); } };
    l.append("What do you want?", i);
    for (const [t, v] of [["Ask", "yes"], ["Cancel", ""]]) row.append(Object.assign(document.createElement("button"), { textContent: t, value: v, formNoValidate: !v }), " ");
    f.append(p, l, row);
    d.append(f);
    document.body.append(d);
    d.onclose = async () => {
      const text = i.value.trim();
      d.remove();
      b.focus();
      if (d.returnValue !== "yes" || !text) return;
      b.disabled = true;
      tell("Sending…");
      const r = await fetch(at, { method: "POST", body: JSON.stringify({ text, about }) }).catch(() => null), out = await r?.json().catch(() => null);
      if (r?.ok) return follow(out.v);
      b.disabled = false;
      tell(out?.error || "It couldn't be sent. Try again.");
    };
    d.showModal();
  };
  // Pressing the button would lose what was selected.
  let picked = "";
  b.addEventListener("pointerdown", () => { picked = String(getSelection()).trim().slice(0, 3500); });
  b.addEventListener("click", () => { ask(picked); picked = ""; });
  addEventListener("canvas-ask", e => { if (b.disabled) tell("Glimmer is still busy with your last question. Ask this when it's done.", 4000); else ask(e.detail); });
  const was = kept("!"), v = kept("?");
  if (was) tell("Glimmer: " + was);
  if (v) follow(Number(v));
})();

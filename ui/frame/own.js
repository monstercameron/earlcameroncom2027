// What the pages of our own, such as sheets and decks, do for the chat around
// them: they make a picture of themselves, and say what the owner wants to
// ask about.
const chat = (() => {
  const inside = parent !== window, tell = m => { if (inside) parent.postMessage(m, location.origin); };
  // Outside the chat, the page has its own way to ask (asks.js).
  const own = !inside && !!document.querySelector("[data-asks]");
  const chat = { inside, can: inside || own, tell, picture: SNAP, ask: (what, text) => {
    const pointed = what + "\n" + text.slice(0, 3500);
    if (own) dispatchEvent(new CustomEvent("canvas-ask", { detail: pointed })); else tell({ pointed });
  } };
  const draw = async () => {
    const root = document.documentElement;
    root.dataset.snap = ""; // without the tools, and all of it
    try { return await chat.picture(); } finally { delete root.dataset.snap; }
  };
  addEventListener("message", async e => {
    const d = inside && e.source === parent && e.origin === location.origin && e.data?.canvasDo;
    if (!d) return;
    if (d.snap) tell({ snap: await draw().catch(e => "error: " + e.message) });
    if (d.save === "png") try {
      const a = document.createElement("a");
      a.href = await draw();
      a.download = document.title + ".png";
      a.click();
      tell({ say: "Saved as a picture." });
    } catch { tell({ say: "The page couldn't be drawn as a picture." }); }
  });
  addEventListener("load", () => tell({ height: document.documentElement.scrollHeight }));
  return chat;
})();

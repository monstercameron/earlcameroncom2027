// For connectors' pages made for ChatGPT before MCP Apps: window.openai, on
// top of the messages that host.js understands. What the page shows comes in
// the frame's name, so that it is there at once.
(() => {
  let from = {}, n = 0, state = null;
  const asked = new Map();
  try { from = JSON.parse(name) || {}; state = JSON.parse(JSON.parse(from.saved).widgetState || "null"); } catch {}
  const r = from.result || {};
  const call = (method, params) => new Promise((ok, no) => {
    const id = "openai-" + ++n;
    asked.set(id, [ok, no]);
    parent.postMessage({ jsonrpc: "2.0", id, method, params }, "*");
  });
  const text = (r.content || []).filter(b => b.type === "text").map(b => b.text).join("\n");
  const o = {
    toolInput: from.input || {}, toolOutput: r.structuredContent || (text ? { text } : null), toolResponseMetadata: r._meta || null, widgetState: state,
    theme: matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light", locale: navigator.language, displayMode: "inline", maxHeight: 4000,
    safeArea: { insets: { top: 0, right: 0, bottom: 0, left: 0 } }, view: { mode: "inline", params: null },
    userAgent: { device: { type: matchMedia("(pointer: coarse)").matches ? "mobile" : "desktop" }, capabilities: { hover: matchMedia("(hover: hover)").matches, touch: navigator.maxTouchPoints > 0 } },
    callTool: (name, args) => call("tools/call", { name, arguments: args || {} }),
    sendFollowUpMessage: ({ prompt }) => call("ui/message", { role: "user", content: [{ type: "text", text: String(prompt) }] }),
    openExternal: ({ href }) => call("ui/open-link", { url: String(href) }),
    requestDisplayMode: async ({ mode }) => { const got = await call("ui/request-display-mode", { mode }); set({ displayMode: got.mode }); return got; },
    setWidgetState: async s => { localStorage.setItem("widgetState", JSON.stringify(s)); set({ widgetState: s }); await call("ui/update-model-context", { structuredContent: s }); },
    notifyIntrinsicHeight: height => parent.postMessage({ jsonrpc: "2.0", method: "ui/notifications/size-changed", params: { height } }, "*"),
  };
  const set = globals => { Object.assign(o, globals); dispatchEvent(new CustomEvent("openai:set_globals", { detail: { globals } })); };
  Object.defineProperty(window, "openai", { value: o, configurable: true, writable: true });
  addEventListener("message", e => {
    const m = e.source === parent && e.data;
    if (!m || m.jsonrpc !== "2.0") return;
    if (asked.has(m.id)) {
      e.stopImmediatePropagation();
      const [ok, no] = asked.get(m.id);
      asked.delete(m.id);
      m.error ? no(new Error(m.error.message)) : ok(m.result);
    } else if (m.method === "ui/notifications/host-context-changed") {
      const { theme, displayMode } = m.params;
      set({ ...theme && { theme }, ...displayMode && { displayMode } });
    }
  });
  call("ui/initialize", { protocolVersion: "2026-01-26", appInfo: { name: "app", version: "1" }, appCapabilities: {} }).then(i => set({ theme: i.hostContext.theme }));
})();

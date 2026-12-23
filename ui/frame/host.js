// The chat's side of a page that a connector gave (MCP Apps, 2026-01-26). The
// page speaks JSON-RPC; what comes back from here is what it is there to
// show, and the answers to what it asks for.
const host = (c, f, { at, link, use, submit, size }) => {
  let modes = null, ready = false;
  // Lockdown was turned on: the sites this page could reach are closed to it.
  new BroadcastChannel("ec-lockdown").onmessage = () => location.reload();
  const say = m => f.contentWindow.postMessage({ jsonrpc: "2.0", ...m }, "*");
  const tell = (method, params) => say({ method, params });
  const dark = matchMedia("(prefers-color-scheme: dark)"), scheme = () => getComputedStyle(document.documentElement).colorScheme;
  const mode = () => document.fullscreenElement ? "fullscreen" : "inline";
  const box = () => ({ displayMode: mode(), containerDimensions: mode() === "inline" ? { width: innerWidth } : { width: innerWidth, height: innerHeight } });
  const theme = () => scheme() === "dark" || scheme() !== "light" && dark.matches ? "dark" : "light";
  const post = async (what, body) => {
    const r = await fetch(at + "/" + what, { method: "POST", body: JSON.stringify(body) });
    if (r.status === 204) return {};
    const out = await r.json();
    if (out.error) throw new Error(out.error);
    return out.out;
  };
  const words = content => [content].flat().filter(b => b && b.type === "text").map(b => b.text).join("\n");
  const does = {
    "ping": () => ({}),
    "ui/initialize": p => {
      modes = p.appCapabilities && p.appCapabilities.availableDisplayModes || null;
      return {
        protocolVersion: "2026-01-26", hostInfo: { name: "Glimmer", version: "1" },
        hostCapabilities: { openLinks: {}, serverTools: {}, serverResources: {}, logging: {}, message: { text: {} }, updateModelContext: { text: {}, structuredContent: {} }, sandbox: { permissions: c.copy ? { clipboardWrite: {} } : {}, csp: c.csp } },
        hostContext: {
          ...box(), theme: theme(), availableDisplayModes: ["inline", "fullscreen"], styles: { variables: c.look }, toolInfo: c.tool ? { tool: c.tool } : undefined,
          locale: navigator.language, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone, userAgent: "glimmer-chat", platform: matchMedia("(pointer: coarse)").matches ? "mobile" : "web",
          deviceCapabilities: { touch: navigator.maxTouchPoints > 0, hover: matchMedia("(hover: hover)").matches },
        },
      };
    },
    "tools/call": p => use(String(p.name), p.arguments),
    "resources/read": p => post("read", { uri: String(p.uri) }),
    "ui/open-link": async p => { if (!await link(String(p.url))) throw new Error("the link wasn't opened"); return {}; },
    "ui/message": p => { const text = words(p.content), no = text ? submit(text) : "there is no text in it"; if (no) throw new Error(no); return {}; },
    "ui/update-model-context": async p => { await post("note", { text: [words(p.content), p.structuredContent && JSON.stringify(p.structuredContent)].filter(Boolean).join("\n") }); return {}; },
    "ui/request-display-mode": async p => {
      if (!modes || modes.includes(p.mode)) try {
        if (p.mode === "fullscreen" && !document.fullscreenElement) await document.documentElement.requestFullscreen();
        if (p.mode === "inline" && document.fullscreenElement) await document.exitFullscreen();
      } catch {}
      return { mode: mode() };
    },
    "ui/notifications/initialized": () => {
      if (ready) return;
      ready = true;
      tell("ui/notifications/tool-input", { arguments: c.start.input });
      tell("ui/notifications/tool-result", c.start.result);
    },
    "ui/notifications/size-changed": p => { if (p.height > 0 && mode() === "inline") { c.sized = true; size(p.height); } },
    "notifications/message": p => console.log("app:", p.data),
  };
  document.addEventListener("fullscreenchange", () => tell("ui/notifications/host-context-changed", box()));
  dark.addEventListener("change", () => tell("ui/notifications/host-context-changed", { theme: theme() }));
  return async m => {
    if (!m.method) return;
    const fn = does[m.method], id = m.id;
    let out;
    try {
      if (!fn) throw Object.assign(new Error("Method not found"), { code: -32601 });
      out = { result: await fn(m.params || {}) };
    } catch (e) { out = { error: { code: e.code || -32000, message: e.message } }; }
    if (id !== undefined) say({ id, ...out });
  };
};

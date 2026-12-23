// Draws a Mermaid diagram or a Vega-Lite chart, with its own small toolbar.
// The source is in the page (a canvas) or in the frame's name (a reply).
glimmer.draw = async (kind, src) => {
  src = src || glimmer.source || "";
  const out = document.getElementById("out"), dark = matchMedia("(prefers-color-scheme: dark)").matches;
  const say = m => { const p = document.createElement("p"); p.textContent = m; out.replaceChildren(p); p.setAttribute("role", "alert"); };
  let svg = "", png;
  try {
    if (kind === "mermaid") {
      mermaid.initialize({ startOnLoad: false, theme: dark ? "dark" : "neutral", securityLevel: "strict", htmlLabels: false, flowchart: { htmlLabels: false }, fontFamily: "Georgia, serif" });
      svg = (await mermaid.render("drawing", src)).svg;
      out.innerHTML = svg;
      const el = out.querySelector("svg"), box = el.viewBox.baseVal;
      if (!el.getAttribute("width") || el.getAttribute("width").includes("%")) el.style.maxWidth = "min(100%," + Math.ceil(box.width * 1.15) + "px)";
      png = () => new Promise((ok, no) => {
        const w = Math.ceil(box.width || 800), h = Math.ceil(box.height || 600), im = new Image();
        el.setAttribute("width", w); el.setAttribute("height", h);
        const text = new XMLSerializer().serializeToString(el);
        el.removeAttribute("height"); el.setAttribute("width", "100%");
        im.onload = () => {
          const c = document.createElement("canvas"), k = Math.min(2, 8000 / Math.max(w, h)), x = c.getContext("2d");
          c.width = w * k; c.height = h * k;
          x.fillStyle = dark ? "#171B1E" : "#fff"; x.fillRect(0, 0, c.width, c.height);
          x.drawImage(im, 0, 0, c.width, c.height);
          ok(c.toDataURL("image/png"));
        };
        im.onerror = () => no(new Error("the picture couldn't be made"));
        im.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(text);
      });
    } else {
      const spec = JSON.parse(src);
      const load = vega.loader({ http: false });
      load.load = async u => { throw new Error("the chart can't load " + u + "; put its data in the spec"); };
      if (!spec.width && !spec.hconcat && !spec.vconcat && !spec.concat && !spec.facet && !spec.repeat) { spec.width = "container"; spec.autosize = spec.autosize || { type: "fit-x", contains: "padding" }; }
      const r = await vegaEmbed(out, spec, { mode: /schema\/vega\/v/.test(spec.$schema || "") ? "vega" : "vega-lite", actions: false, renderer: "svg", theme: dark ? "dark" : undefined, loader: load, config: { background: "transparent" } });
      svg = await r.view.toSVG();
      png = () => r.view.toImageURL("png", 2);
    }
  } catch (e) {
    say("This couldn't be drawn: " + String(e.message || e).split("\n").slice(0, 3).join(" "));
    dispatchEvent(new ErrorEvent("error", { message: "The diagram has a mistake: " + (e.message || e) }));
    return;
  }
  const bar = document.createElement("div");
  const button = (text, fn) => { const b = document.createElement("button"); b.type = "button"; b.textContent = text; b.onclick = fn; bar.append(b); return b; };
  const get = (url, name) => { const a = document.createElement("a"); a.href = url; a.download = name; a.click(); };
  button("SVG", () => get("data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg), "diagram.svg")).title = "Download as SVG";
  button("PNG", async () => get(await png(), "diagram.png")).title = "Download as PNG";
  if (document.fullscreenEnabled) button("Full screen", () => document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen());
  bar.id = "bar";
  document.body.append(bar);
};

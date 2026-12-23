// A picture: the page as it is now, in an SVG, on a canvas. What a page
// loads from elsewhere it has inside already, or not at all. SNAP in the
// other scripts becomes this.
async () => {
  const w = "snap" in document.documentElement.dataset ? Math.min(Math.max(innerWidth, document.documentElement.scrollWidth), 3000) : innerWidth, h = Math.min(Math.max(document.documentElement.scrollHeight, 200), 4000), root = document.documentElement.cloneNode(true);
  const was = [...document.documentElement.querySelectorAll("*")], now = [...root.querySelectorAll("*")];
  was.forEach((e, i) => {
    const n = now[i];
    if (e.localName === "canvas") try {
      const img = document.createElement("img");
      img.src = e.toDataURL();
      for (const a of e.attributes) if (a.name !== "width" && a.name !== "height") img.setAttribute(a.name, a.value);
      img.style.cssText += ";width:" + e.clientWidth + "px;height:" + e.clientHeight + "px";
      n.replaceWith(img);
    } catch {}
    if (e.localName === "img" && !e.src.startsWith("data:") && e.complete && e.naturalWidth) try {
      const c = document.createElement("canvas"), k = Math.min(1, 2000 / e.naturalWidth);
      c.width = e.naturalWidth * k;
      c.height = e.naturalHeight * k;
      c.getContext("2d").drawImage(e, 0, 0, c.width, c.height);
      n.src = c.toDataURL();
      n.removeAttribute("srcset");
    } catch {}
    if (e.localName === "input") { n.setAttribute("value", e.value); e.checked ? n.setAttribute("checked", "") : n.removeAttribute("checked"); }
    if (e.localName === "textarea") n.textContent = e.value;
    if (e.localName === "option") e.selected ? n.setAttribute("selected", "") : n.removeAttribute("selected");
  });
  for (const e of root.querySelectorAll("script, style, link, iframe, noscript")) e.remove();
  const css = [...document.styleSheets, ...document.adoptedStyleSheets].flatMap(s => { try { return [...s.cssRules].map(r => r.cssText); } catch { return []; } }).join("\n").replace(/:root\b/g, "html");
  const style = document.createElement("style");
  style.textContent = css + "\nhtml{display:block;color-scheme:" + (matchMedia("(prefers-color-scheme: dark)").matches && /dark/.test(getComputedStyle(document.documentElement).colorScheme) ? "dark" : "light") + "}*{animation:none!important;transition:none!important}";
  (root.querySelector("head") || root).append(style);
  const page = new XMLSerializer().serializeToString(root).replace(/[\x00-\x08\x0b\x0c\x0e-\x1f]/g, "");
  const img = new Image();
  img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="' + w + '" height="' + h + '"><foreignObject width="100%" height="100%">' + page + "</foreignObject></svg>");
  await img.decode();
  const c = document.createElement("canvas"), g = c.getContext("2d");
  c.width = w; c.height = h;
  const back = [document.body, document.documentElement].map(e => getComputedStyle(e).backgroundColor).find(b => !/, 0\)$|transparent/.test(b));
  g.fillStyle = back || (/^dark/.test(getComputedStyle(document.documentElement).colorScheme) ? "#121212" : "#fff");
  g.fillRect(0, 0, w, h);
  g.drawImage(img, 0, 0);
  return c.toDataURL("image/png");
}

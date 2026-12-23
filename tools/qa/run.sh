#!/usr/bin/env bash
# tools/qa/run.sh [base-url]: every browser check in docs/quality.md against a running
# production build (default https://127.0.0.1:18443, the container). Needs
# google-chrome-stable and Node 22 (mise exec node@22 -- ./run.sh). Exits 1 if
# any check fails.
set -u
cd "$(dirname "$0")"
base=${1:-https://127.0.0.1:18443}
[ -d node_modules ] || npm install --silent
fail=0
step() { echo; echo "== $*"; "$@" || fail=1; }
step node audit.mjs "$base"
step node keyboard.mjs "$base/" 1440
step node keyboard.mjs "$base/es" 390
for s in light dark; do step node theme-flash.mjs "$base/" "$s"; step node theme-flash.mjs "$base/encores" "$s"; done
step node theme-flash.mjs "$base/es/encores" dark choose-light
step node images.mjs 390 "$base/" "$base/encores"
for page in / /es/encores /services; do
  for preset in mobile desktop; do
    flags=(--throttling-method=devtools); [ "$preset" = desktop ] && flags=(--preset=desktop)
    out="out/lh-${preset}${page//\//_}.json"
    CHROME_PATH=${CHROME_PATH:-/usr/bin/google-chrome-stable} node_modules/.bin/lighthouse "$base$page" "${flags[@]}" \
      --chrome-flags="--headless=new --no-sandbox --ignore-certificate-errors" --output=json --output-path="$out" --quiet
    node -e '
      const r = JSON.parse(require("fs").readFileSync(process.argv[1])), c = r.categories;
      const min = { performance: 90, accessibility: 100, "best-practices": 100, seo: 100 };
      const s = Object.fromEntries(Object.keys(c).map(k => [k, Math.round(c[k].score * 100)]));
      const low = Object.entries(min).filter(([k, v]) => s[k] < v);
      console.log(process.argv[2], JSON.stringify(s), low.length ? "BELOW: " + low.map(([k]) => k).join(",") : "ok");
      process.exit(low.length ? 1 : 0)' "$out" "$preset $page" || fail=1
  done
done
echo; [ $fail = 0 ] && echo "QA: all checks passed" || echo "QA: FAILED"
exit $fail

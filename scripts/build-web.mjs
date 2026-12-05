import { build } from "esbuild";
import { cp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";

const out = "internal/web/dist";
await rm(out, { recursive: true, force: true });
await mkdir(out, { recursive: true });

await build({
  entryPoints: ["web/src/app.js"],
  bundle: true,
  minify: true,
  sourcemap: false,
  format: "esm",
  target: ["es2020"],
  outdir: out,
  entryNames: "app",
  assetNames: "assets/[name]-[hash]",
  loader: { ".css": "css", ".png": "file", ".svg": "file" },
  logLevel: "info",
});

for (const f of ["sw.js", "manifest.webmanifest"]) {
  const src = `web/src/${f}`;
  if (existsSync(src)) await cp(src, `${out}/${f}`);
}
for (const d of ["icons", "assets"]) {
  const src = `web/src/${d}`;
  if (existsSync(src)) await cp(src, `${out}/${d}`, { recursive: true });
}

// Fingerprint the bundle so a new build gets a new URL. index.html itself is
// served with no-cache, so clients pick up the new ?v= even if the old app.js
// is still cached.
const digest = createHash("sha256");
for (const f of ["app.js", "app.css"]) digest.update(await readFile(`${out}/${f}`));
const ver = digest.digest("hex").slice(0, 10);
let html = await readFile("web/src/index.html", "utf8");
for (const f of ["app.js", "app.css"]) html = html.replaceAll(`/${f}`, `/${f}?v=${ver}`);
await writeFile(`${out}/index.html`, html);

console.log("web build ->", out, `(v=${ver})`);

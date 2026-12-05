import { build } from "esbuild";
import { cp, mkdir, rm } from "node:fs/promises";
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

for (const f of ["index.html", "sw.js", "manifest.webmanifest"]) {
  const src = `web/src/${f}`;
  if (existsSync(src)) await cp(src, `${out}/${f}`);
}
for (const d of ["icons", "assets"]) {
  const src = `web/src/${d}`;
  if (existsSync(src)) await cp(src, `${out}/${d}`, { recursive: true });
}
console.log("web build ->", out);

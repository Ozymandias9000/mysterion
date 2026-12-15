// Copies the site's static files into public/ (served free by Workers static assets). Pages are
// drawn by the Worker from the database; the first load of that database is scripts/load.mjs.
// Usage: node scripts/build.mjs
import { readdirSync, mkdirSync, rmSync, copyFileSync, cpSync, existsSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const final = join(root, "public");
const out = join(root, "public.next"); // built aside, then copied in, so a running wrangler dev never sees a half-built site

rmSync(out, { recursive: true, force: true });
mkdirSync(join(out, "assets", "fonts"), { recursive: true });
for (const f of ["base.css", "theme.css", "app.js"]) copyFileSync(join(root, "static", f), join(out, "assets", f));
for (const f of readdirSync(join(root, "static", "fonts"))) copyFileSync(join(root, "static", "fonts", f), join(out, "assets", "fonts", f));
// The admin page: served only through the Worker's Access check (run_worker_first: /admin/*).
mkdirSync(join(out, "admin"), { recursive: true });
for (const f of ["index.html", "admin.js", "admin.css"]) copyFileSync(join(root, "static", "admin", f), join(out, "admin", f));

cpSync(out, final, { recursive: true, force: true });
(function prune(dir, rel = "") {
  for (const d of readdirSync(dir, { withFileTypes: true })) {
    const r = join(rel, d.name);
    if (!existsSync(join(out, r))) rmSync(join(dir, d.name), { recursive: true, force: true });
    else if (d.isDirectory()) prune(join(dir, d.name), r);
  }
})(final);
rmSync(out, { recursive: true, force: true });
console.log("built public/");

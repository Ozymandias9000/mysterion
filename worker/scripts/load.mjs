// The first load of the entries table: every file in ../prompts as SQL, for
//   wrangler d1 execute mysterion --remote --file load.sql
// An entry already in the table is left alone (ON CONFLICT DO NOTHING), so running it twice
// changes nothing; but run it once only: it would bring back an entry purged from the bin.
// Usage: node scripts/load.mjs [out.sql]   (default load.sql in worker/)
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { decode, split } from "../src/entry.ts";
import { renderMarkdown } from "../static/markdown.js";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const prompts = join(root, "..", "prompts");
const outFile = process.argv[2] || join(root, "load.sql");
const MAX = 95_000; // D1 refuses a statement over 100 KB

const q = (s) => "'" + String(s).replace(/'/g, "''") + "'";
const sql = [];
const add = (s) => {
  if (Buffer.byteLength(s) > MAX) throw new Error(`statement over ${MAX} bytes: ${s.slice(0, 80)}`);
  sql.push(s);
};

let n = 0;
for (const name of readdirSync(prompts).filter((f) => /^[a-z0-9]+(-[a-z0-9]+)*\.md$/.test(f)).sort()) {
  const id = name.slice(0, -3);
  const file = readFileSync(join(prompts, name), "utf8");
  const d = decode(id, file);
  if (d.kind !== "ok") throw new Error(`${name}: ${d.reason}`);
  const { head, body } = split(file);
  const sha = createHash("sha256").update(file).digest("hex");
  add(`INSERT INTO entries (id, head, body, html, sha, deleted_at) VALUES (${q(id)}, ${q(head)}, ${q(body)}, '', ${q(sha)}, NULL) ON CONFLICT (id) DO NOTHING;`);
  if (d.entry.text.kind !== "withheld") add(`UPDATE entries SET html = ${q(renderMarkdown(d.entry.title, d.entry.body))} WHERE id = ${q(id)} AND html = '';`);
  n++;
}
for (const name of readdirSync(join(prompts, "licenses")).sort()) {
  add(`INSERT INTO licenses (path, text) VALUES (${q("licenses/" + name)}, ${q(readFileSync(join(prompts, "licenses", name), "utf8"))}) ON CONFLICT (path) DO NOTHING;`);
}
writeFileSync(outFile, sql.join("\n") + "\n");
console.log(`wrote ${n} entries to ${outFile}`);

// Imperative shell for the entries table: the one writer (putEntry), reads, and the list cached
// per catalog version. Every decision about a file is in entry.ts.
import { renderMarkdown } from "../static/markdown.js";
import { type Entry, type Listing, decode, encode, join, listing, sha, split } from "./entry.ts";

export interface StoreEnv {
  DB: D1Database;
}

export type Row = { id: string; head: string; body: string; html: string; sha: string; deleted_at: string | null };

/** The entry's rendered text: the summary stands in for a link-only entry's withheld text. */
const htmlOf = (e: Entry) => (e.text.kind === "withheld" ? "" : renderMarkdown(e.title, e.body));

export type Prepared = { kind: "ok"; statement: D1PreparedStatement; entry: Entry } | { kind: "refused"; reason: string };

// putEntry is the only way a file reaches the table: it is decoded first (a file the CLI could not
// read is refused), then stored with its caches. deletedAt null lists it.
export async function putEntry(env: StoreEnv, id: string, file: string, deletedAt: string | null = null, html?: string): Promise<Prepared> {
  const d = decode(id, file);
  if (d.kind === "refused") return d;
  const parts = split(file)!;
  const statement = env.DB.prepare(
    `INSERT INTO entries (id, head, body, html, sha, deleted_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)
     ON CONFLICT (id) DO UPDATE SET head = excluded.head, body = excluded.body, html = excluded.html, sha = excluded.sha, deleted_at = excluded.deleted_at`,
  ).bind(id, parts.head, parts.body, html ?? htmlOf(d.entry), await sha(file), deletedAt);
  return { kind: "ok", statement, entry: d.entry };
}

/** Rewrites a stored entry through a pure change of its decoded form; listed or not as before.
 * When the change keeps the text, the rendered copy is kept too (no markdown work). */
export async function rewrite(env: StoreEnv, row: Row, change: (e: Entry) => Entry): Promise<Prepared> {
  const d = decode(row.id, join(row.head, row.body));
  if (d.kind === "refused") return d;
  const next = change(d.entry);
  const sameText = next.body === d.entry.body && next.title === d.entry.title && next.text.kind === d.entry.text.kind;
  return putEntry(env, row.id, encode(next), row.deleted_at, sameText ? row.html : undefined);
}

export const getRow = (env: StoreEnv, id: string) => env.DB.prepare("SELECT * FROM entries WHERE id = ?1").bind(id).first<Row>();
export const getListed = (env: StoreEnv, id: string) => env.DB.prepare("SELECT * FROM entries WHERE id = ?1 AND deleted_at IS NULL").bind(id).first<Row>();

export type Catalog = {
  version: number;
  list: Listing[]; // listed entries, one from each source in turn (the page re-ranks by votes)
  files: Record<string, string>; // path -> sha256 of every listed file and licence, for `mysterion sync`
};

// One isolate's copy of the list, keyed by the catalog version: any change raises the version,
// so this copy is never stale, and a view whose isolate holds it reads one row for the list.
let held: Catalog | null = null;

export async function catalog(env: StoreEnv): Promise<Catalog> {
  const v = await env.DB.prepare("SELECT version FROM catalog WHERE one = 1").first<{ version: number }>();
  const version = v?.version ?? 0;
  if (held && held.version === version) return held;
  const [entries, licenses] = await env.DB.batch([
    env.DB.prepare("SELECT id, head, sha FROM entries WHERE deleted_at IS NULL"),
    env.DB.prepare("SELECT path, text FROM licenses"),
  ]);
  const list: Listing[] = [];
  const files: Record<string, string> = {};
  for (const r of entries.results as { id: string; head: string; sha: string }[]) {
    const l = listing(r.id, r.head);
    if (!l) continue;
    list.push(l);
    files[`${r.id}.md`] = r.sha;
  }
  for (const r of licenses.results as { path: string; text: string }[]) files[r.path] = await sha(r.text);
  // Before any votes, the list takes one entry from each source in turn (most-starred source
  // first), so no single author fills the first screen.
  list.sort((a, b) => a.id.localeCompare(b.id));
  const seen = new Map<string, number>();
  const turn = new Map<string, number>();
  for (const l of list) {
    const n = seen.get(l.from) ?? 0;
    turn.set(l.id, n);
    seen.set(l.from, n + 1);
  }
  list.sort((a, b) => turn.get(a.id)! - turn.get(b.id)! || b.engagement - a.engagement || a.id.localeCompare(b.id));
  held = { version, list, files };
  return held;
}

/** Test hook: forget the isolate's copy. */
export const forget = () => void (held = null);

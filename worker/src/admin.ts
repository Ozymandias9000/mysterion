// The admin page's API (/admin/api/*) and the submission approval the CLI shares. index.ts lets a
// request in here only after access.ts said yes. Every bulk action answers with the calls that
// undo it, so the page offers Undo without keeping its own copy of anything.
import { type Submission, parseSubmission } from "./core.ts";
import { CATEGORIES, type Entry, encode, fields, isID, slugify } from "./entry.ts";
import { now, readSource } from "./follow.ts";
import { type GitHubEnv, type Repo, entryFor, findFiles, licenceFor, parseLink, proposeId, raw, readRepo } from "./github.ts";
import { type Row, putEntry, rewrite } from "./store.ts";
import { bodyOf, textHash } from "./texts.ts";

export interface AdminEnv extends GitHubEnv {
  DB: D1Database;
}

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json; charset=utf-8", "cache-control": "no-store" } });
const bad = (message: string) => json(400, { error: "bad_request", message });

type Undo = { path: string; body: unknown }[];
const categoryIds = new Set(CATEGORIES.map((c) => c.id));
const MAX_IDS = 500;

function ids(b: Record<string, unknown>): string[] | null {
  const v = b.ids;
  if (!Array.isArray(v) || v.length === 0 || v.length > MAX_IDS || !v.every((x) => typeof x === "string" && isID(x))) return null;
  return [...new Set(v as string[])];
}
const inList = (n: number) => Array.from({ length: n }, (_, i) => `?${i + 1}`).join(", ");

// ---- the page's data ----

export type PendingRow = Submission & { id: string; created_at: number };

async function state(env: AdminEnv, email: string): Promise<Response> {
  const [entries, subs] = await env.DB.batch([
    env.DB.prepare("SELECT e.id, e.head, e.deleted_at, COALESCE(t.count, 0) AS votes, x.error FROM entries e LEFT JOIN tallies t ON t.prompt_id = e.id LEFT JOIN texts x ON x.prompt_id = e.id"),
    env.DB.prepare("SELECT * FROM pending ORDER BY created_at"),
  ]);
  const list = (entries.results as { id: string; head: string; deleted_at: string | null; votes: number; error: string | null }[]).map((r) => {
    const f = fields(r.head);
    const g = typeof f === "string" ? {} : f;
    const repo = /^https:\/\/github\.com\/([^/]+\/[^/]+)/.exec(g.source ?? "")?.[1] ?? "";
    return {
      id: r.id,
      title: g.title ?? r.id,
      author: g.author ?? "",
      category: g.category ?? "",
      kind: g.kind ?? "",
      source: g.source ?? "",
      from: repo || (g.source ? new URL(g.source).host : "pasted"),
      license: g.license ?? "",
      needs_files: g.needs_files === "true",
      read_failed: g.read_failed_at ? (r.error ?? "could not read the link") : null,
      votes: r.votes,
      deleted_at: r.deleted_at,
    };
  });
  return json(200, { email, categories: CATEGORIES, entries: list, submissions: subs.results });
}

// ---- library: delete, restore, move, remove ----

async function setDeleted(env: AdminEnv, list: string[], at: string | null): Promise<string[]> {
  const where = at ? "deleted_at IS NULL" : "deleted_at IS NOT NULL";
  const { results } = await env.DB.prepare(`UPDATE entries SET deleted_at = ?${list.length + 1} WHERE ${where} AND id IN (${inList(list.length)}) RETURNING id`)
    .bind(...list, at)
    .all<{ id: string }>();
  return results.map((r) => r.id);
}

async function remove(env: AdminEnv, list: string[]): Promise<string[]> {
  const { results } = await env.DB.prepare(`DELETE FROM entries WHERE id IN (${inList(list.length)}) RETURNING id`).bind(...list).all<{ id: string }>();
  return results.map((r) => r.id);
}

/** move puts each entry in its category ({id: category}); the undo moves them back. */
async function move(env: AdminEnv, moves: Record<string, string>): Promise<{ moved: string[]; undo: Undo; refused: Record<string, string> }> {
  const list = Object.keys(moves);
  const { results } = await env.DB.prepare(`SELECT * FROM entries WHERE id IN (${inList(list.length)})`).bind(...list).all<Row>();
  const back: Record<string, string> = {};
  const refused: Record<string, string> = {};
  const stmts: D1PreparedStatement[] = [];
  for (const row of results) {
    const f = fields(row.head);
    const was = typeof f === "string" ? "" : (f.category ?? "");
    if (was === moves[row.id]) continue;
    const p = await rewrite(env, row, (e: Entry) => ({ ...e, category: moves[row.id] }));
    if (p.kind === "refused") refused[row.id] = p.reason;
    else {
      stmts.push(p.statement);
      back[row.id] = was;
    }
  }
  if (stmts.length) await env.DB.batch(stmts);
  return { moved: Object.keys(back), undo: Object.keys(back).length ? [{ path: "/admin/api/entries/move", body: { moves: back } }] : [], refused };
}

// ---- review: approve, reject, restore ----

/** The entry a submission becomes: its text pasted, or followed from its link (read now). */
export function submissionEntry(s: Submission, id: string, text: { kind: "pasted" } | { kind: "followed"; hash: string; readAt: string; body: string }): Entry {
  return {
    id,
    title: s.title,
    author: s.author,
    summary: s.summary,
    kind: s.kind,
    category: s.category,
    source: s.source,
    origin: { kind: "contributed" },
    text: text.kind === "pasted" ? { kind: "pasted" } : { kind: "followed", hash: text.hash, readAt: text.readAt, changedAt: null, failedAt: null },
    needsFiles: false,
    body: text.kind === "pasted" ? s.body : text.body,
  };
}

/** A free id from a title: the slug, else the slug with -2, -3 … */
async function freeId(env: AdminEnv, title: string, taken: Set<string>): Promise<string | null> {
  const slug = slugify(title) || "entry";
  const { results } = await env.DB.prepare("SELECT id FROM entries WHERE id = ?1 OR id LIKE ?1 || '-%'").bind(slug).all<{ id: string }>();
  const used = new Set([...results.map((r) => r.id), ...taken]);
  for (let i = 1; i < 1000; i++) {
    const id = i === 1 ? slug : `${slug.slice(0, 74)}-${i}`;
    if (!used.has(id)) return id;
  }
  return null;
}

export type Approved = { submission: string; id: string } | { submission: string; error: string };

/** approve turns submissions into listed entries and takes them off the queue, one batch each. */
export async function approve(env: AdminEnv, subIds: string[], categories: Record<string, string> = {}): Promise<{ done: Approved[]; undo: Undo }> {
  const { results } = await env.DB.prepare(`SELECT * FROM pending WHERE id IN (${inList(subIds.length)})`).bind(...subIds).all<PendingRow>();
  const done: Approved[] = [];
  const created: string[] = [];
  const restored: PendingRow[] = [];
  const taken = new Set<string>();
  for (const id of subIds) {
    const r = results.find((x) => x.id === id);
    if (!r) {
      done.push({ submission: id, error: "not in the queue" });
      continue;
    }
    const s: Submission = { ...r, category: categoryIds.has(categories[id] ?? "") ? categories[id] : r.category };
    let text: Parameters<typeof submissionEntry>[2] = { kind: "pasted" };
    if (!s.body.trim()) {
      const read = await readSource(s.source);
      if (read.kind === "failed") {
        done.push({ submission: id, error: `could not read the link: ${read.error}` });
        continue;
      }
      text = { kind: "followed", hash: read.hash, readAt: now(), body: read.body };
    }
    const entryId = await freeId(env, s.title, taken);
    if (!entryId) {
      done.push({ submission: id, error: "no free id for this title" });
      continue;
    }
    const p = await putEntry(env, entryId, encode(submissionEntry(s, entryId, text)));
    if (p.kind === "refused") {
      done.push({ submission: id, error: p.reason });
      continue;
    }
    await env.DB.batch([p.statement, env.DB.prepare("DELETE FROM pending WHERE id = ?1").bind(id)]);
    taken.add(entryId);
    created.push(entryId);
    restored.push(r);
    done.push({ submission: id, id: entryId });
  }
  const undo: Undo = created.length
    ? [{ path: "/admin/api/entries/remove", body: { ids: created } }, { path: "/admin/api/submissions/restore", body: { submissions: restored } }]
    : [];
  return { done, undo };
}

async function reject(env: AdminEnv, subIds: string[]): Promise<{ rejected: string[]; undo: Undo }> {
  const { results } = await env.DB.prepare(`DELETE FROM pending WHERE id IN (${inList(subIds.length)}) RETURNING *`).bind(...subIds).all<PendingRow>();
  return { rejected: results.map((r) => r.id), undo: results.length ? [{ path: "/admin/api/submissions/restore", body: { submissions: results } }] : [] };
}

/** restore puts rejected or approved-then-undone submissions back, each checked like a new one. */
async function restoreSubmissions(env: AdminEnv, rows: unknown): Promise<Response> {
  if (!Array.isArray(rows) || rows.length === 0 || rows.length > MAX_IDS) return bad("submissions must be a list");
  const stmts: D1PreparedStatement[] = [];
  for (const r of rows as Record<string, unknown>[]) {
    const s = parseSubmission(r);
    if (s.kind === "bad_request") return bad(s.reason);
    if (typeof r.id !== "string" || !/^[A-Za-z0-9-]{1,40}$/.test(r.id) || typeof r.created_at !== "number") return bad("each submission needs its id and time");
    const x = s.submission;
    stmts.push(
      env.DB.prepare("INSERT INTO pending (id, title, author, summary, kind, category, source, body, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9) ON CONFLICT DO NOTHING")
        .bind(r.id, x.title, x.author, x.summary, x.kind, x.category, x.source, x.body, r.created_at),
    );
  }
  await env.DB.batch(stmts);
  return json(200, { restored: rows.length });
}

// ---- import ----

const IMPORT_CHUNK = 5; // files per request: each is a GitHub read and a markdown render (free plan: 10 ms CPU, 50 subrequests)

async function knownSources(env: AdminEnv): Promise<Map<string, { id: string; deleted: boolean }>> {
  const { results } = await env.DB.prepare("SELECT id, head, deleted_at FROM entries").all<{ id: string; head: string; deleted_at: string | null }>();
  const out = new Map<string, { id: string; deleted: boolean }>();
  for (const r of results) {
    const src = /^source: "?([^"\n]+)"?$/m.exec(r.head)?.[1];
    out.set("id:" + r.id, { id: r.id, deleted: r.deleted_at !== null });
    if (src) out.set(sameSource(src), { id: r.id, deleted: r.deleted_at !== null });
  }
  return out;
}
// Two links name the same file whatever branch name they use (blob/HEAD, blob/main …).
const sameSource = (s: string) => s.replace(/^https:\/\/github\.com\/([^/]+)\/([^/]+)\/blob\/[^/]+\//i, (_, o, r) => `gh:${o.toLowerCase()}/${r.toLowerCase()}/`);

/** find lists every file a link holds that could become an entry, with its licence. */
async function find(env: AdminEnv, url: string): Promise<Response> {
  const p = parseLink(url);
  if (p.kind === "refused") return bad(p.reason);
  const repo = await readRepo(env, p.link);
  if (repo.kind === "failed") return bad(repo.reason);
  const r = repo.value;
  const paths = findFiles(r.tree, p.link).slice(0, 300);
  const known = await knownSources(env);
  const seen = new Map<string, string | null>();
  const items = [];
  for (const path of paths) {
    const { licence } = await licenceFor(r, path, seen);
    const id = proposeId(p.link, path);
    const source = `https://github.com/${p.link.owner}/${p.link.repo}/blob/${r.ref}/${path}`;
    const have = known.get(sameSource(source)) ?? known.get("id:" + id);
    items.push({ path, id, kind: path.endsWith("SKILL.md") ? "skill" : "prompt", license: licence?.spdx ?? null, have: have ? { id: have.id, deleted: have.deleted } : null });
  }
  return json(200, { repo: `${p.link.owner}/${p.link.repo}`, url, ref: r.ref, stars: r.stars, truncated: r.truncated, items });
}

/** importFiles makes entries of up to IMPORT_CHUNK files from one link; the undo removes them. */
async function importFiles(env: AdminEnv, b: Record<string, unknown>): Promise<Response> {
  if (typeof b.url !== "string") return bad("url is required");
  const p = parseLink(b.url);
  if (p.kind === "refused") return bad(p.reason);
  const category = typeof b.category === "string" && categoryIds.has(b.category) ? b.category : null;
  if (!category) return bad("pick a category");
  const paths = Array.isArray(b.paths) ? b.paths.filter((x): x is string => typeof x === "string") : [];
  if (paths.length === 0 || paths.length > IMPORT_CHUNK) return bad(`send 1 to ${IMPORT_CHUNK} paths at a time`);
  const repo = await readRepo(env, p.link);
  if (repo.kind === "failed") return bad(repo.reason);
  const r: Repo = repo.value;
  const found = new Set(findFiles(r.tree, p.link));
  const known = await knownSources(env);
  const seen = new Map<string, string | null>();
  const results: ({ path: string; id: string; license: string; needs_files: boolean } | { path: string; error: string })[] = [];
  const created: string[] = [];
  const today = now().slice(0, 10);
  for (const path of paths) {
    if (!found.has(path)) {
      results.push({ path, error: "not found under this link" });
      continue;
    }
    const id = proposeId(p.link, path);
    const source = `https://github.com/${p.link.owner}/${p.link.repo}/blob/${r.ref}/${path}`;
    const have = known.get(sameSource(source)) ?? known.get("id:" + id);
    if (have) {
      results.push({ path, error: have.deleted ? `in the bin as ${have.id}: restore it there` : `already in the library as ${have.id}` });
      continue;
    }
    const text = await raw(p.link, r.readRef, path);
    if (text.kind === "failed") {
      results.push({ path, error: `could not read it: ${text.reason}` });
      continue;
    }
    const lic = await licenceFor(r, path, seen);
    const body = bodyOf(text.value);
    const made = entryFor(id, { link: p.link, ref: r.ref, path, text: text.value, hash: body ? await textHash(body) : "", tree: r.tree, licence: lic.licence, stars: r.stars, category, today, now: now() });
    if (made.kind === "refused") {
      results.push({ path, error: made.reason });
      continue;
    }
    const put = await putEntry(env, id, made.file);
    if (put.kind === "refused") {
      results.push({ path, error: put.reason });
      continue;
    }
    const stmts = [put.statement];
    const lf = made.entry.origin.kind === "seed" && made.entry.origin.license.kind === "copied" ? made.entry.origin.license.file : "";
    if (lf && lic.text) stmts.push(env.DB.prepare("INSERT INTO licenses (path, text) VALUES (?1, ?2) ON CONFLICT (path) DO NOTHING").bind(lf, lic.text));
    await env.DB.batch(stmts);
    created.push(id);
    known.set("id:" + id, { id, deleted: false });
    results.push({ path, id, license: made.entry.text.kind === "withheld" ? "link-only" : (lic.licence?.spdx ?? ""), needs_files: made.entry.needsFiles });
  }
  return json(200, { results, undo: created.length ? [{ path: "/admin/api/entries/remove", body: { ids: created } }] : [] });
}

// ---- routing ----

export async function adminAPI(req: Request, env: AdminEnv, email: string, path: string): Promise<Response> {
  if (path === "state" && req.method === "GET") return state(env, email);
  if (req.method !== "POST") return json(405, { error: "method_not_allowed" });
  const text = await req.text();
  if (text.length > 2 * 1024 * 1024) return bad("too large");
  let b: Record<string, unknown>;
  try {
    b = JSON.parse(text);
    if (typeof b !== "object" || b === null) throw new Error();
  } catch {
    return bad("body must be JSON");
  }
  const stamp = new Date().toISOString();
  switch (path) {
    case "entries/delete": {
      const list = ids(b);
      if (!list) return bad("ids must be a list of entry ids");
      const done = await setDeleted(env, list, stamp);
      return json(200, { deleted: done, undo: done.length ? [{ path: "/admin/api/entries/restore", body: { ids: done } }] : [] });
    }
    case "entries/restore": {
      const list = ids(b);
      if (!list) return bad("ids must be a list of entry ids");
      const done = await setDeleted(env, list, null);
      return json(200, { restored: done, undo: done.length ? [{ path: "/admin/api/entries/delete", body: { ids: done } }] : [] });
    }
    case "entries/remove": {
      const list = ids(b);
      if (!list) return bad("ids must be a list of entry ids");
      return json(200, { removed: await remove(env, list), undo: [] });
    }
    case "entries/move": {
      const moves = b.moves as Record<string, unknown> | undefined;
      if (typeof moves !== "object" || moves === null) return bad("moves must map entry ids to categories");
      const m = Object.entries(moves);
      if (m.length === 0 || m.length > MAX_IDS || !m.every(([k, v]) => isID(k) && typeof v === "string" && categoryIds.has(v))) return bad("moves must map entry ids to categories");
      return json(200, await move(env, moves as Record<string, string>));
    }
    case "submissions/approve": {
      const list = Array.isArray(b.ids) ? b.ids.filter((x): x is string => typeof x === "string") : [];
      if (list.length === 0 || list.length > 10) return bad("approve 1 to 10 submissions at a time");
      return json(200, await approve(env, list, (b.categories as Record<string, string>) ?? {}));
    }
    case "submissions/reject": {
      const list = Array.isArray(b.ids) ? b.ids.filter((x): x is string => typeof x === "string") : [];
      if (list.length === 0 || list.length > MAX_IDS) return bad("ids must be a list of submission ids");
      return json(200, await reject(env, list));
    }
    case "submissions/restore":
      return restoreSubmissions(env, b.submissions);
    case "find":
      return typeof b.url === "string" ? find(env, b.url) : bad("url is required");
    case "import":
      return importFiles(env, b);
  }
  return json(404, { error: "not_found" });
}

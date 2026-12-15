// Imperative shell for followed texts: the scheduled re-read, the live-copy API older CLIs read,
// and the owner's held updates. Every decision is in texts.ts; every write of an entry goes
// through store.ts putEntry.
import { decode, fields, followed, join, withText } from "./entry.ts";
import { type Row, getListed, rewrite } from "./store.ts";
import { MAX_BYTES, type LegacyRow, type NextText, type Read, type TextRow, afterRead, approveHeld, bodyOf, foldLegacy, followable, rawURL, rejectHeld, textHash } from "./texts.ts";

export interface FollowEnv {
  DB: D1Database;
}

const BATCH = 20; // sources re-read per scheduled run (free plan: 50 subrequests per invocation)
export const BIN_DAYS = 30; // a deleted entry stays restorable this long, then the cron purges it
export const now = () => new Date().toISOString().replace(/\.\d+Z$/, "Z");

export async function readSource(link: string): Promise<Read> {
  if (!followable(link)) return { kind: "failed", error: "not an https link" };
  try {
    const r = await fetch(rawURL(link), { headers: { "user-agent": "mysterion" }, signal: AbortSignal.timeout(10_000) });
    if (!r.url.startsWith("https://")) return { kind: "failed", error: "redirected off https" };
    if (!r.ok) return { kind: "failed", error: `answered ${r.status}` };
    if (Number(r.headers.get("content-length") ?? 0) > MAX_BYTES) return { kind: "failed", error: "larger than 256 KB" };
    const buf = await r.arrayBuffer();
    if (buf.byteLength > MAX_BYTES) return { kind: "failed", error: "larger than 256 KB" };
    let text: string;
    try {
      text = new TextDecoder("utf-8", { fatal: true }).decode(buf);
    } catch {
      return { kind: "failed", error: "not UTF-8 text" };
    }
    const body = bodyOf(text);
    if (body === null || body.includes("\u0000")) return { kind: "failed", error: "no text" };
    return { kind: "ok", body, hash: await textHash(body) };
  } catch (e) {
    return { kind: "failed", error: String(e).slice(0, 200) };
  }
}

const getText = (env: FollowEnv, id: string) => env.DB.prepare("SELECT * FROM texts WHERE prompt_id = ?1").bind(id).first<LegacyRow>();

// Writing a row clears the columns an older Worker kept here (the live copy, failed_at): the
// file holds those now.
const COLS = ["prompt_id", "checked_at", "error", "held_hash", "held_body", "held_read_at", "dismissed_hash"] as const;
const UPSERT = `INSERT INTO texts (${COLS.join(", ")}) VALUES (${COLS.map((_, i) => `?${i + 1}`).join(", ")})
  ON CONFLICT (prompt_id) DO UPDATE SET ${COLS.slice(1).map((c) => `${c} = excluded.${c}`).join(", ")},
  failed_at = NULL, live_hash = NULL, live_body = NULL, live_html = NULL, live_read_at = NULL`;
const putText = (env: FollowEnv, row: TextRow) => env.DB.prepare(UPSERT).bind(...COLS.map((c) => row[c]));

// store writes the texts row and, when the text changed, the entry's file, in one batch.
async function store(env: FollowEnv, entry: Row, row: TextRow, text: NextText | null): Promise<string | null> {
  const stmts = [putText(env, row)];
  if (text) {
    const p = await rewrite(env, entry, (e) => withText(e, text));
    if (p.kind === "refused") return p.reason;
    stmts.push(p.statement);
  }
  await env.DB.batch(stmts);
  return null;
}

// refresh re-reads one listed entry's source and stores what afterRead decides.
export async function refresh(env: FollowEnv, id: string): Promise<string> {
  const entry = await getListed(env, id);
  const d = entry && decode(id, join(entry.head, entry.body));
  const cur = d?.kind === "ok" ? followed(d.entry) : null;
  if (!entry || d?.kind !== "ok" || !cur) return "not followed";
  const [prev, read, tally] = await Promise.all([
    getText(env, id),
    readSource(d.entry.source),
    env.DB.prepare("SELECT count FROM tallies WHERE prompt_id = ?1").bind(id).first<{ count: number }>(),
  ]);
  const { row, text, outcome } = afterRead(prev, id, cur, read, tally?.count ?? 0, now());
  const refused = await store(env, entry, row, text);
  return refused ? "refused: " + refused : outcome;
}

// foldOld moves live copies an older Worker kept in texts into their entries' files (once: the
// rows are cleared as they are written).
async function foldOld(env: FollowEnv): Promise<number> {
  const { results } = await env.DB.prepare("SELECT * FROM texts WHERE live_hash IS NOT NULL").all<LegacyRow>();
  let n = 0;
  for (const old of results) {
    const entry = await getRow(env, old.prompt_id);
    const d = entry && decode(entry.id, join(entry.head, entry.body));
    const cur = d?.kind === "ok" ? followed(d.entry) : null;
    const f = cur && foldLegacy(old, cur);
    if (!entry || !f) continue;
    if (!(await store(env, entry, f.row, f.text))) n++;
  }
  return n;
}
const getRow = (env: FollowEnv, id: string) => env.DB.prepare("SELECT * FROM entries WHERE id = ?1").bind(id).first<Row>();

// rereadOldest is the cron's work: fold old rows, purge the bin past BIN_DAYS, then re-read the
// BATCH listed followed sources checked longest ago (never-checked first).
export async function rereadOldest(env: FollowEnv): Promise<Record<string, string>> {
  const folded = await foldOld(env);
  const cutoff = new Date(Date.now() - BIN_DAYS * 86400_000).toISOString();
  const purged = await env.DB.prepare("DELETE FROM entries WHERE deleted_at IS NOT NULL AND deleted_at < ?1").bind(cutoff).run();
  const { results } = await env.DB.prepare(
    "SELECT e.id, e.head, t.checked_at FROM entries e LEFT JOIN texts t ON t.prompt_id = e.id WHERE e.deleted_at IS NULL",
  ).all<{ id: string; head: string; checked_at: string | null }>();
  const due = results
    .filter((r) => /^text_hash: /m.test(r.head))
    .sort((a, b) => (a.checked_at ?? "").localeCompare(b.checked_at ?? "") || a.id.localeCompare(b.id))
    .slice(0, BATCH)
    .map((r) => r.id);
  const out: Record<string, string> = {};
  for (let i = 0; i < due.length; i += 5) {
    const part = due.slice(i, i + 5);
    const res = await Promise.all(part.map((id) => refresh(env, id).catch((e) => "error: " + String(e))));
    part.forEach((id, k) => (out[id] = res[k]));
  }
  console.log(JSON.stringify({ event: "reread", folded, purged: purged.meta.changes ?? 0, results: out }));
  return out;
}

const jsonRes = (status: number, body: unknown, cache = "no-store") =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json; charset=utf-8", "cache-control": cache } });

type Times = { hash: string; read_at: string; changed_at?: string; failed_at?: string };
const times = (t: { hash: string; readAt: string; changedAt: string | null; failedAt: string | null }): Times => ({
  hash: t.hash,
  read_at: t.readAt,
  ...(t.changedAt ? { changed_at: t.changedAt } : {}),
  ...(t.failedAt ? { failed_at: t.failedAt } : {}),
});

// GET /api/texts and /api/texts/<id>: each followed entry's text, as CLIs before the
// file-by-file sync (/api/library) read it.
export async function texts(env: FollowEnv, id: string | null): Promise<Response> {
  if (id === null) {
    const { results } = await env.DB.prepare("SELECT id, head FROM entries WHERE deleted_at IS NULL").all<{ id: string; head: string }>();
    const out: Record<string, Times> = {};
    for (const r of results) {
      const f = fields(r.head); // the list needs no bodies
      if (typeof f !== "string" && f.text_hash) out[r.id] = times({ hash: f.text_hash, readAt: f.read_at ?? "", changedAt: f.text_changed_at || null, failedAt: f.read_failed_at || null });
    }
    return jsonRes(200, { texts: out }, "public, max-age=60");
  }
  const entry = await getListed(env, id);
  const d = entry && decode(id, join(entry.head, entry.body));
  const t = d?.kind === "ok" ? followed(d.entry) : null;
  if (!t || d?.kind !== "ok") return jsonRes(404, { error: "not_found" });
  return jsonRes(200, { ...times(t), body: d.entry.body });
}

// Owner: /api/updates lists held changes; POST /api/updates/<id> makes one live, DELETE turns
// it down (the current text stays and that version is not held again).
export async function updates(req: Request, env: FollowEnv, id: string | null): Promise<Response> {
  if (req.method === "GET" && id === null) {
    const { results } = await env.DB.prepare(
      `SELECT t.*, e.head, COALESCE(v.count, 0) AS votes FROM texts t JOIN entries e ON e.id = t.prompt_id AND e.deleted_at IS NULL
       LEFT JOIN tallies v ON v.prompt_id = t.prompt_id WHERE t.held_hash IS NOT NULL ORDER BY t.held_read_at`,
    ).all<TextRow & { head: string; votes: number }>();
    return jsonRes(200, {
      updates: results.map((r) => ({ id: r.prompt_id, hash: r.held_hash, read_at: r.held_read_at, live_hash: /^text_hash: (\S+)$/m.exec(r.head)?.[1] ?? "", votes: r.votes, body: r.held_body })),
    });
  }
  if (id === null) return jsonRes(404, { error: "not_found" });
  if (req.method !== "POST" && req.method !== "DELETE") return jsonRes(405, { error: "method_not_allowed" });
  const [entry, row] = await Promise.all([getListed(env, id), getText(env, id)]);
  if (!entry || !row) return jsonRes(404, { error: "not_found", message: "no held change for this entry" });
  if (req.method === "DELETE") {
    const next = rejectHeld(row);
    if (!next) return jsonRes(404, { error: "not_found", message: "no held change for this entry" });
    await env.DB.batch([putText(env, next)]);
    return new Response(null, { status: 204 });
  }
  const yes = approveHeld(row);
  if (!yes) return jsonRes(404, { error: "not_found", message: "no held change for this entry" });
  const refused = await store(env, entry, yes.row, yes.text);
  return refused ? jsonRes(409, { error: "refused", message: refused }) : new Response(null, { status: 204 });
}

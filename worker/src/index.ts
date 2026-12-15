// Imperative shell: HTTP, Turnstile, D1, rate limits. Decisions live in core.ts.

import { type AccessEnv, admin } from "./access.ts";
import { adminAPI, approve } from "./admin.ts";
import { parseSubmission, parseVote, sameSecret } from "./core.ts";
import { join } from "./entry.ts";
import { rereadOldest, texts, updates } from "./follow.ts";
import { notFound, page, sigils } from "./site.ts";
import { catalog, getListed } from "./store.ts";

interface Env extends AccessEnv {
  DB: D1Database;
  ASSETS: Fetcher;
  WRITE_LIMIT: RateLimit;
  TURNSTILE_SECRET: string;
  TURNSTILE_SITE_KEY?: string;
  VOTER_SALT: string;
  OWNER_TOKEN: string;
  GITHUB_TOKEN?: string;
}

const json = (status: number, body: unknown, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json; charset=utf-8", "cache-control": "no-store", ...headers },
  });

const ip = (req: Request) => req.headers.get("cf-connecting-ip") ?? "unknown";

async function sha256(s: string): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function hmac(key: string, s: string): Promise<string> {
  const k = await crypto.subtle.importKey("raw", new TextEncoder().encode(key), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  const d = await crypto.subtle.sign("HMAC", k, new TextEncoder().encode(s));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

type BotCheck = { kind: "passed" } | { kind: "failed" } | { kind: "unavailable" };

async function turnstile(env: Env, token: string, remoteip: string): Promise<BotCheck> {
  const form = new FormData();
  form.append("secret", env.TURNSTILE_SECRET);
  form.append("response", token);
  form.append("remoteip", remoteip);
  try {
    const r = await fetch("https://challenges.cloudflare.com/turnstile/v0/siteverify", { method: "POST", body: form });
    if (!r.ok) return { kind: "unavailable" };
    const out = (await r.json()) as { success?: boolean };
    return out.success ? { kind: "passed" } : { kind: "failed" };
  } catch {
    return { kind: "unavailable" };
  }
}

async function readJSON(req: Request): Promise<unknown> {
  const text = await req.text();
  if (text.length > 64 * 1024) return null;
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

async function limited(env: Env, req: Request): Promise<boolean> {
  const { success } = await env.WRITE_LIMIT.limit({ key: ip(req) });
  return !success;
}

async function vote(req: Request, env: Env): Promise<Response> {
  const v = parseVote(await readJSON(req));
  switch (v.kind) {
    case "bad_request":
      return json(400, { error: "bad_request", message: v.reason });
    case "unknown_prompt":
      return json(400, { error: "unknown_prompt" });
  }
  if (await limited(env, req)) return json(429, { error: "rate_limited" });
  if (!(await getListed(env, v.prompt))) return json(400, { error: "unknown_prompt" });
  let voter: string;
  switch (v.voter.kind) {
    case "browser": {
      const check = await turnstile(env, v.voter.token, ip(req));
      if (check.kind === "failed") return json(403, { error: "bot_check_failed" });
      if (check.kind === "unavailable") return json(503, { error: "bot_check_unavailable" });
      voter = "b:" + (await sha256(v.voter.browserId));
      break;
    }
    case "address":
      voter = "a:" + (await hmac(env.VOTER_SALT, ip(req)));
      break;
  }
  const [ins, tally] = await env.DB.batch([
    env.DB.prepare("INSERT INTO votes (prompt_id, voter, created_at) VALUES (?1, ?2, ?3) ON CONFLICT DO NOTHING RETURNING prompt_id").bind(v.prompt, voter, Date.now()),
    env.DB.prepare("SELECT count FROM tallies WHERE prompt_id = ?1").bind(v.prompt),
  ]);
  const count = (tally.results[0] as { count: number } | undefined)?.count ?? 0;
  const counted = ins.results.length === 1;
  // A counted vote drops the cached tallies here, so the voter's next page view shows it.
  if (counted) await caches.default.delete(new Request(new URL("/api/votes", req.url).toString()));
  return json(200, { prompt: v.prompt, count, counted });
}

// allCounts reads every tally, cached for 30 s per Cloudflare location so page views do not
// each read every row.
async function allCounts(req: Request, env: Env, ctx: ExecutionContext): Promise<Record<string, number>> {
  const cache = caches.default;
  const key = new Request(new URL("/api/votes", req.url).toString());
  const hit = await cache.match(key);
  if (hit) return ((await hit.json()) as { counts: Record<string, number> }).counts;
  const { results } = await env.DB.prepare("SELECT prompt_id, count FROM tallies").all<{ prompt_id: string; count: number }>();
  const out: Record<string, number> = {};
  for (const r of results) out[r.prompt_id] = r.count;
  ctx.waitUntil(cache.put(key, json(200, { counts: out }, { "cache-control": "public, max-age=30" })));
  return out;
}

async function counts(req: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
  const id = new URL(req.url).searchParams.get("id");
  if (id) {
    const row = await env.DB.prepare("SELECT count FROM tallies WHERE prompt_id = ?1").bind(id).first<{ count: number }>();
    return json(200, { prompt: id, count: row?.count ?? 0 });
  }
  return json(200, { counts: await allCounts(req, env, ctx) }, { "cache-control": "public, max-age=30" });
}

async function submit(req: Request, env: Env): Promise<Response> {
  const s = parseSubmission(await readJSON(req));
  if (s.kind === "bad_request") return json(400, { error: "bad_request", message: s.reason });
  if (await limited(env, req)) return json(429, { error: "rate_limited" });
  if (s.token) {
    const check = await turnstile(env, s.token, ip(req));
    if (check.kind === "failed") return json(403, { error: "bot_check_failed" });
    if (check.kind === "unavailable") return json(503, { error: "bot_check_unavailable" });
  }
  const queued = await env.DB.prepare("SELECT COUNT(*) AS n FROM pending").first<{ n: number }>();
  if ((queued?.n ?? 0) >= 500) return json(503, { error: "queue_full", message: "The review queue is full. Try again later." });
  const id = crypto.randomUUID().slice(0, 8);
  const x = s.submission;
  await env.DB.prepare("INSERT INTO pending (id, title, author, summary, kind, category, source, body, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)")
    .bind(id, x.title, x.author, x.summary, x.kind, x.category, x.source, x.body, Date.now())
    .run();
  return json(202, { id, status: "pending" });
}

function owner(req: Request, env: Env): boolean {
  const h = req.headers.get("authorization") ?? "";
  return h.startsWith("Bearer ") && sameSecret(h.slice(7), env.OWNER_TOKEN ?? "");
}

async function pending(req: Request, env: Env, id: string | null): Promise<Response> {
  if (!owner(req, env)) return json(401, { error: "unauthorized" });
  if (req.method === "GET" && !id) {
    const { results } = await env.DB.prepare("SELECT id, title, author, summary, kind, category, source, body, created_at FROM pending ORDER BY created_at").all();
    return json(200, {
      submissions: results.map((r) => ({ ...r, created_at: new Date(r.created_at as number).toISOString() })),
    });
  }
  if (req.method === "DELETE" && id) {
    const r = await env.DB.prepare("DELETE FROM pending WHERE id = ?1").bind(id).run();
    return r.meta.changes === 1 ? new Response(null, { status: 204 }) : json(404, { error: "not_found" });
  }
  // Approve: the submission becomes a listed entry (the same step as the admin page's Approve).
  if (req.method === "POST" && id) {
    const { done } = await approve(env, [id]);
    const d = done[0];
    if ("id" in d) return json(200, { submission: id, id: d.id });
    return d.error === "not in the queue" ? json(404, { error: "not_found" }) : json(409, { error: "refused", message: d.error });
  }
  return json(405, { error: "method_not_allowed" });
}

// GET /api/library: every listed file's sha256 (entries and licence texts), for `mysterion sync`.
// GET /api/library/files?path=…&path=…: up to 50 of those files.
async function library(req: Request, env: Env, files: boolean): Promise<Response> {
  if (!files) {
    const cat = await catalog(env);
    return json(200, { version: cat.version, files: cat.files });
  }
  const paths = [...new Set(new URL(req.url).searchParams.getAll("path"))];
  if (paths.length === 0 || paths.length > 50) return json(400, { error: "bad_request", message: "ask for 1 to 50 paths" });
  const ids = paths.filter((p) => /^[a-z0-9-]+\.md$/.test(p)).map((p) => p.slice(0, -3));
  const lics = paths.filter((p) => p.startsWith("licenses/"));
  const out: Record<string, string> = {};
  const q = (n: number) => Array.from({ length: n }, (_, i) => `?${i + 1}`).join(", ");
  if (ids.length) {
    const { results } = await env.DB.prepare(`SELECT id, head, body FROM entries WHERE deleted_at IS NULL AND id IN (${q(ids.length)})`).bind(...ids).all<{ id: string; head: string; body: string }>();
    for (const r of results) out[`${r.id}.md`] = join(r.head, r.body);
  }
  if (lics.length) {
    const { results } = await env.DB.prepare(`SELECT path, text FROM licenses WHERE path IN (${q(lics.length)})`).bind(...lics).all<{ path: string; text: string }>();
    for (const r of results) out[r.path] = r.text;
  }
  return json(200, { files: out });
}

// Everything under /admin: Cloudflare Access is in front of it, and this checks Access's signed
// token again, so a request that did not come through Access for an allowed email is refused.
async function adminRoute(req: Request, env: Env, p: string): Promise<Response> {
  const who = await admin(req, env);
  if (who.kind === "refused") {
    console.warn(JSON.stringify({ event: "admin_refused", path: p, reason: who.reason }));
    return p.startsWith("/admin/api/") ? json(403, { error: "forbidden", message: who.reason }) : new Response(`Not allowed: ${who.reason}.\n`, { status: 403, headers: { "content-type": "text/plain; charset=utf-8", "cache-control": "no-store" } });
  }
  if (p.startsWith("/admin/api/")) {
    // A change must come from the admin page itself, never from a form on another site that
    // rides the signed-in browser.
    if (req.method !== "GET" && req.headers.get("sec-fetch-site") !== "same-origin") return json(403, { error: "forbidden", message: "changes come from the admin page only" });
    const res = await adminAPI(req, env, who.email, p.slice("/admin/api/".length));
    console.log(JSON.stringify({ event: "admin", path: p, method: req.method, status: res.status }));
    return res;
  }
  if (p === "/admin") return Response.redirect(new URL("/admin/", req.url).toString(), 301);
  const res = await env.ASSETS.fetch(req);
  const h = new Headers(res.headers);
  h.set("cache-control", "no-store");
  return new Response(res.body, { status: res.status, headers: h });
}

export default {
  async fetch(req: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
    const url = new URL(req.url);
    const p = url.pathname;
    try {
      if (p === "/api/votes" && req.method === "GET") return await counts(req, env, ctx);
      if (p === "/api/votes" && req.method === "POST") return await vote(req, env);
      if (p === "/api/submissions" && req.method === "POST") return await submit(req, env);
      if (p === "/api/pending") return await pending(req, env, null);
      if (p.startsWith("/api/pending/")) return await pending(req, env, decodeURIComponent(p.slice("/api/pending/".length)));
      if (p === "/api/texts" && req.method === "GET") return await texts(env, null);
      if (p.startsWith("/api/texts/") && req.method === "GET") return await texts(env, decodeURIComponent(p.slice("/api/texts/".length)));
      if (p === "/api/updates" || p.startsWith("/api/updates/")) {
        if (!owner(req, env)) return json(401, { error: "unauthorized" });
        return await updates(req, env, p === "/api/updates" ? null : decodeURIComponent(p.slice("/api/updates/".length)));
      }
      if (p === "/api/library" && req.method === "GET") return await library(req, env, false);
      if (p === "/api/library/files" && req.method === "GET") return await library(req, env, true);
      if (p === "/api/sigils.svg" && req.method === "GET") return await sigils(env);
      if (p.startsWith("/api/")) return json(404, { error: "not_found" });
      if (p === "/admin" || p.startsWith("/admin/")) return await adminRoute(req, env, p);
      if (req.method === "GET" && (p === "/" || p.startsWith("/p/") || p === "/submit/" || p === "/submit" || p === "/cli/" || p === "/cli")) return await page(req, env, () => allCounts(req, env, ctx));
      const asset = await env.ASSETS.fetch(req);
      if (asset.status !== 404 || req.method !== "GET") return asset;
      return notFound({ siteKey: env.TURNSTILE_SITE_KEY || "" });
    } catch (e) {
      console.error(JSON.stringify({ event: "api_error", path: p, error: String(e) }));
      return json(500, { error: "internal" });
    }
  },
  async scheduled(_c: ScheduledController, env: Env): Promise<void> {
    try {
      await rereadOldest(env);
    } catch (e) {
      console.error(JSON.stringify({ event: "reread_error", error: String(e), stack: (e as Error).stack }));
      throw e;
    }
  },
} satisfies ExportedHandler<Env>;

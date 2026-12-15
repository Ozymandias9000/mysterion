// The public pages, drawn per request from the database (the list from the catalog, the open
// entry from its row) with the markup in static/render.js. A page view is one Worker request.
import { addForm, chart, cliPage, layout, reader, sigilSheet } from "../static/render.js";
import { CATEGORIES, type Entry, decode, join } from "./entry.ts";
import { type Catalog, catalog, getListed } from "./store.ts";

export interface SiteEnv {
  DB: D1Database;
  TURNSTILE_SITE_KEY?: string;
}

const catName = Object.fromEntries(CATEGORIES.map((c) => [c.id, c.name]));
// Cloudflare's always-pass test key unless the deploy sets the real one.
const siteKey = (env: SiteEnv) => env.TURNSTILE_SITE_KEY || "1x00000000000000000000AA";

/** The reader's entry shape (render.js) from a decoded entry. */
export function readerEntry(e: Entry) {
  const t = e.text.kind === "followed" ? e.text : null;
  const lic = e.origin.kind === "seed" ? e.origin.license : null;
  return {
    id: e.id,
    title: e.title,
    author: e.author,
    summary: e.summary,
    kind: e.kind,
    category: e.category,
    source: e.source,
    license: lic?.kind === "copied" ? lic.spdx : "",
    linkOnly: e.text.kind === "withheld",
    needsFiles: e.needsFiles,
    followed: t !== null,
    readAt: t?.readAt ?? "",
    changedAt: t?.changedAt ?? "",
    failedAt: t?.failedAt ?? "",
    seed: e.origin.kind === "seed",
    engagement: e.origin.kind === "seed" ? e.origin.engagement : null,
    body: e.body,
  };
}

const html = (status: number, body: string) =>
  new Response(body, { status, headers: { "content-type": "text/html; charset=utf-8", "cache-control": "no-store" } });

export async function page(req: Request, env: SiteEnv, counts: () => Promise<Record<string, number>>): Promise<Response> {
  const path = new URL(req.url).pathname;
  const m = /^\/p\/([a-z0-9-]+)(\/?)$/.exec(path);
  if (m && !m[2]) return Response.redirect(new URL(`/p/${m[1]}/`, req.url).toString(), 301);
  const [cat, c] = await Promise.all([catalog(env), counts().catch(() => ({}) as Record<string, number>)]);
  const sorted = cat.list
    .map((l, i) => ({ l, i, votes: c[l.id] ?? 0 }))
    .sort((a, b) => b.votes - a.votes || a.i - b.i);
  const site = { siteKey: siteKey(env), counts: c };
  if (path === "/cli/" || path === "/cli") {
    return html(200, layout(site, { title: "CLI · Mysterion", description: "Install and use the Mysterion CLI (mys) for prompts and agent skills.", page: "cli", body: `<main class="solo">${cliPage()}</main>` }));
  }
  if (path === "/submit/" || path === "/submit") {
    return html(200, layout(site, { title: "Add · Mysterion", description: "Suggest a prompt or agent skill for Mysterion.", page: "submit", body: `<main class="solo">${addForm(CATEGORIES, { local: false })}</main>` }));
  }
  const id = path === "/" ? sorted[0]?.l.id : m?.[1];
  const row = id ? await getListed(env, id) : null;
  const d = row ? decode(row.id, join(row.head, row.body)) : null;
  if (!row || d?.kind !== "ok") return notFound(site);
  const e = d.entry;
  const rows = sorted.map(({ l, votes }, i) => ({ e: l, rank: i + 1, votes }));
  const body = `<main class="grid">${chart(rows, { current: e.id, catName, categories: CATEGORIES, view: null, sprite: sprite(cat) })}${reader(readerEntry(e), { mode: "public", votes: c[e.id] ?? 0, render: () => row.html })}</main>`;
  const index = path === "/";
  return html(200, layout(site, { title: index ? "Mysterion" : `${e.title} · Mysterion`, description: e.summary, page: index ? "index" : "prompt", id: e.id, body }));
}

export function notFound(site: { siteKey: string }): Response {
  return html(404, layout(site, { title: "Not found · Mysterion", description: "Not found", page: "404", body: `<main class="solo"><h1 class="r-title">Not found</h1></main>` }));
}

const sprite = (cat: Catalog) => `/api/sigils.svg?v=${cat.version}`;

// GET /api/sigils.svg?v=<version>: every listed entry's sigil in one sheet; the version in the
// URL changes with the list, so a browser keeps a sheet for good.
export async function sigils(env: SiteEnv): Promise<Response> {
  const cat = await catalog(env);
  return new Response(sigilSheet(["mysterion", ...cat.list.map((l) => l.id)]), {
    headers: { "content-type": "image/svg+xml", "cache-control": "public, max-age=31536000, immutable" },
  });
}

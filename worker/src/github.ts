// Import from GitHub links: which skills a repo, folder or file holds, under which licence, and
// the entry each becomes. The rules are the seed generator's (scripts/seeds/make_seeds.py): a
// source with no licence keeps no text (link-only), a skill whose text uses other files from its
// folder is marked needs_files, and every entry follows its source link. Pure functions first;
// the GitHub reads at the end.
import { type Entry, encode, slugify } from "./entry.ts";
import { bodyOf } from "./texts.ts";

export type Link = { owner: string; repo: string; ref: string | null; path: string; file: boolean };

/** parseLink reads https://github.com/<o>/<r>[/tree|blob/<ref>/<path>]. */
export function parseLink(raw: string): { kind: "ok"; link: Link } | { kind: "refused"; reason: string } {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return { kind: "refused", reason: "not a link" };
  }
  if (u.protocol !== "https:" || u.hostname !== "github.com") return { kind: "refused", reason: "only https://github.com links" };
  const p = u.pathname.replace(/\/+$/, "").split("/").slice(1).map(decodeURIComponent);
  if (p.length < 2 || !/^[A-Za-z0-9_.-]+$/.test(p[0]) || !/^[A-Za-z0-9_.-]+$/.test(p[1])) return { kind: "refused", reason: "not a GitHub repository link" };
  const repo = p[1].replace(/\.git$/, "");
  if (p.length === 2) return { kind: "ok", link: { owner: p[0], repo, ref: null, path: "", file: false } };
  if ((p[2] !== "tree" && p[2] !== "blob") || p.length < 4) return { kind: "refused", reason: "use a link to a repository, a folder (…/tree/…) or a file (…/blob/…)" };
  return { kind: "ok", link: { owner: p[0], repo, ref: p[3], path: p.slice(4).join("/"), file: p[2] === "blob" } };
}

export type TreeItem = { path: string; type: string };
export type Licence = { spdx: string; file: string } | null; // null: no licence found, link-only

const SKIP_DOCS = /^(readme|changelog|license|licence|contributing|code_of_conduct|security|agents|claude)(\..*)?$/i;
const SKIP_DIRS = /(^|\/)(\.git|\.github|node_modules|vendor|dist|build|test|tests|examples?)(\/|$)/;
const dir = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
const under = (p: string, d: string) => d === "" || p.startsWith(d + "/");

/** The files under the link that become entries: SKILL.md files, else markdown prompts. */
export function findFiles(tree: TreeItem[], link: Link): string[] {
  const blobs = tree.filter((t) => t.type === "blob").map((t) => t.path);
  if (link.file) return blobs.includes(link.path) && /\.md$/i.test(link.path) ? [link.path] : [];
  const inside = blobs.filter((p) => under(p, link.path) && !SKIP_DIRS.test(p.slice(link.path.length)));
  const skills = inside.filter((p) => base(p) === "SKILL.md");
  if (skills.length) return skills.sort();
  return inside.filter((p) => /\.md$/i.test(p) && !SKIP_DOCS.test(base(p))).sort();
}

/** The licence files that could govern a path: its own folder's first, then the repository's. */
export function licenceFiles(tree: TreeItem[], path: string): { folder: string | null; root: string | null } {
  const blobs = new Set(tree.filter((t) => t.type === "blob").map((t) => t.path));
  const pick = (d: string) => ["LICENSE", "LICENSE.txt", "LICENSE.md", "LICENCE", "COPYING"].map((n) => (d ? `${d}/${n}` : n)).find((p) => blobs.has(p)) ?? null;
  const d = dir(path);
  return { folder: d && base(path) === "SKILL.md" ? pick(d) : null, root: pick("") };
}

/** spdxOf recognises a licence text, as make_seeds.py repo_license does; unknown is no licence. */
export function spdxOf(text: string): string | null {
  const head = text.slice(0, 400);
  if (head.includes("MIT License") || text.includes("Permission is hereby granted, free of charge")) return "MIT";
  if (head.includes("Apache License")) return "Apache-2.0";
  if (head.includes("CC0") || head.includes("Creative Commons Zero")) return "CC0-1.0";
  if (/BSD 3-Clause|Redistribution and use in source and binary forms/.test(text)) return /Neither the name/.test(text) ? "BSD-3-Clause" : "BSD-2-Clause";
  if (/ISC License|Permission to use, copy, modify, and\/or distribute/.test(text)) return "ISC";
  if (/This is free and unencumbered software released into the public domain/.test(text)) return "Unlicense";
  return null;
}

/** A licence file's place in the library: licenses/<owner>__<repo>[__<folder>].txt. */
export function licencePath(link: Pick<Link, "owner" | "repo">, folder: string | null): string {
  const safe = (s: string) => s.replace(/[^A-Za-z0-9._-]/g, "-");
  return `licenses/${safe(link.owner)}__${safe(link.repo)}${folder ? "__" + safe(base(folder)) : ""}.txt`;
}

/** needsFiles is make_seeds.py self_contained turned round: a SKILL.md whose text names files beside it. */
export function needsFiles(tree: TreeItem[], path: string, body: string): boolean {
  if (base(path) !== "SKILL.md") return false;
  const d = dir(path);
  const siblings = tree
    .filter((t) => t.type === "blob" && under(t.path, d) && t.path !== path)
    .map((t) => t.path.slice(d ? d.length + 1 : 0))
    .filter((rel) => !rel.startsWith("agents/") && !/^licen[cs]e/i.test(rel));
  return siblings.some((rel) => {
    const top = rel.split("/")[0];
    return body.includes(rel) || (rel.includes("/") && body.includes(top + "/")) || body.includes(base(rel));
  });
}

/** The proposed id: <repo>-<skill folder or file name>, or just <repo> when they are the same. */
export function proposeId(link: Pick<Link, "repo">, path: string): string {
  const name = base(path) === "SKILL.md" ? base(dir(path)) || link.repo : base(path).replace(/\.md$/i, "");
  const r = slugify(link.repo), n = slugify(name);
  return (!n || n === r ? r : `${r}-${n}`).slice(0, 80).replace(/-+$/, "");
}

const humanize = (s: string) => {
  const t = s.replace(/[-_]/g, " ").trim();
  return t.slice(0, 1).toUpperCase() + t.slice(1);
};
const oneLine = (s: string) => s.replace(/\s+/g, " ").trim();
function cut(s: string, n = 280): string {
  s = oneLine(s);
  if (s.length <= n) return s;
  const m = new RegExp(`^(.{40,${n}}?[.!?])\\s`).exec(s);
  return m ? m[1] : s.slice(0, n - 1).trimEnd() + "…";
}

/** name and description from a source's own front matter (flat key: value lines only). */
export function sourceMeta(text: string): { name: string; description: string } {
  const t = text.replace(/\r\n?/g, "\n");
  const out = { name: "", description: "" };
  if (!t.startsWith("---\n")) return out;
  const end = t.indexOf("\n---", 4);
  if (end < 0) return out;
  const lines = t.slice(4, end).split("\n");
  for (let i = 0; i < lines.length; i++) {
    const m = /^(name|description):\s*(.*)$/.exec(lines[i]);
    if (!m) continue;
    let v = m[2].trim();
    if (v === ">" || v === "|" || v === ">-" || v === "|-") {
      const more: string[] = [];
      while (i + 1 < lines.length && /^\s+\S/.test(lines[i + 1])) more.push(lines[++i].trim());
      v = more.join(" ");
    }
    if (/^["'].*["']$/.test(v)) v = v.slice(1, -1);
    out[m[1] as "name" | "description"] = v;
  }
  return out;
}

export type Facts = {
  link: Link;
  ref: string; // the ref the source link names (HEAD for a whole repository)
  path: string;
  text: string; // the file as read
  hash: string; // textHash of its body
  tree: TreeItem[];
  licence: Licence;
  stars: number;
  category: string;
  today: string; // YYYY-MM-DD
  now: string; // RFC 3339
};

/** entryFor is the entry one source file becomes. */
export function entryFor(id: string, f: Facts): { kind: "ok"; file: string; entry: Entry } | { kind: "refused"; reason: string } {
  const body = bodyOf(f.text);
  const meta = sourceMeta(f.text);
  const isSkill = base(f.path) === "SKILL.md";
  const fallbackName = isSkill ? base(dir(f.path)) || f.link.repo : base(f.path).replace(/\.md$/i, "");
  const heading = body ? /^# (.+)$/m.exec(body)?.[1] ?? "" : "";
  const title = humanize(meta.name || (isSkill ? fallbackName : heading || fallbackName)).slice(0, 120);
  const firstPara = body ? body.split("\n\n").find((p) => p.trim() && !p.startsWith("#")) ?? "" : "";
  const summary = cut(meta.description || firstPara || title);
  const copied = f.licence !== null && body !== null;
  const source = `https://github.com/${f.link.owner}/${f.link.repo}/blob/${f.ref}/${f.path.split("/").map(encodeURIComponent).join("/")}`;
  const entry: Entry = {
    id,
    title,
    author: f.link.owner.slice(0, 80),
    summary,
    kind: isSkill ? "skill" : "prompt",
    category: f.category,
    source,
    origin: {
      kind: "seed",
      engagement: { count: f.stars, metric: `GitHub stars on ${f.link.owner}/${f.link.repo}`, url: `https://github.com/${f.link.owner}/${f.link.repo}`, date: f.today },
      license: copied ? { kind: "copied", spdx: f.licence!.spdx, file: f.licence!.spdx === "CC0-1.0" ? "" : f.licence!.file } : { kind: "link_only" },
    },
    text: copied ? { kind: "followed", hash: f.hash, readAt: f.now, changedAt: null, failedAt: null } : { kind: "withheld" },
    needsFiles: copied && needsFiles(f.tree, f.path, body!),
    body: copied ? body! : "",
  };
  if (!title || !summary) return { kind: "refused", reason: "no title or summary in the file" };
  return { kind: "ok", file: encode(entry), entry };
}

// ---- shell: GitHub reads ----

export type GitHubEnv = { GITHUB_TOKEN?: string };
export type Fetched<T> = { kind: "ok"; value: T } | { kind: "failed"; reason: string };

async function gh<T>(env: GitHubEnv, path: string): Promise<Fetched<T>> {
  const headers: Record<string, string> = { "user-agent": "mysterion", accept: "application/vnd.github+json" };
  if (env.GITHUB_TOKEN) headers.authorization = `Bearer ${env.GITHUB_TOKEN}`;
  try {
    const r = await fetch(`https://api.github.com${path}`, { headers, signal: AbortSignal.timeout(10_000) });
    if (r.status === 404) return { kind: "failed", reason: "not found on GitHub (or private)" };
    if (r.status === 403 || r.status === 429) return { kind: "failed", reason: "GitHub is limiting requests; try again in a while" };
    if (!r.ok) return { kind: "failed", reason: `GitHub answered ${r.status}` };
    return { kind: "ok", value: (await r.json()) as T };
  } catch (e) {
    return { kind: "failed", reason: "GitHub did not answer: " + String(e).slice(0, 100) };
  }
}

export async function raw(link: Pick<Link, "owner" | "repo">, ref: string, path: string): Promise<Fetched<string>> {
  try {
    const url = `https://raw.githubusercontent.com/${link.owner}/${link.repo}/${ref}/${path.split("/").map(encodeURIComponent).join("/")}`;
    const r = await fetch(url, { headers: { "user-agent": "mysterion" }, signal: AbortSignal.timeout(10_000) });
    if (!r.ok) return { kind: "failed", reason: `answered ${r.status}` };
    const buf = await r.arrayBuffer();
    if (buf.byteLength > 256 * 1024) return { kind: "failed", reason: "larger than 256 KB" };
    return { kind: "ok", value: new TextDecoder("utf-8", { fatal: true }).decode(buf) };
  } catch (e) {
    return { kind: "failed", reason: String(e).slice(0, 100) };
  }
}

export type Repo = { link: Link; ref: string; readRef: string; stars: number; tree: TreeItem[]; truncated: boolean };

/** One repository's facts: stars, default branch and every file path (2 GitHub calls). */
export async function readRepo(env: GitHubEnv, link: Link): Promise<Fetched<Repo>> {
  const meta = await gh<{ stargazers_count: number; default_branch: string; private?: boolean }>(env, `/repos/${link.owner}/${link.repo}`);
  if (meta.kind === "failed") return meta;
  const readRef = link.ref ?? meta.value.default_branch;
  const tree = await gh<{ tree: TreeItem[]; truncated: boolean }>(env, `/repos/${link.owner}/${link.repo}/git/trees/${encodeURIComponent(readRef)}?recursive=1`);
  if (tree.kind === "failed") return tree;
  return {
    kind: "ok",
    value: { link, ref: link.ref ?? "HEAD", readRef, stars: meta.value.stargazers_count ?? 0, tree: tree.value.tree ?? [], truncated: Boolean(tree.value.truncated) },
  };
}

/** The licence for one path, with its text (one read per licence file, remembered in seen). */
export async function licenceFor(repo: Repo, path: string, seen: Map<string, string | null>): Promise<{ licence: Licence; text: string | null }> {
  const files = licenceFiles(repo.tree, path);
  for (const f of [files.folder, files.root]) {
    if (!f) continue;
    if (!seen.has(f)) {
      const r = await raw(repo.link, repo.readRef, f);
      seen.set(f, r.kind === "ok" ? r.value : null);
    }
    const text = seen.get(f) ?? null;
    if (text === null) continue;
    const spdx = spdxOf(text);
    // A licence file we cannot name is no licence we can rely on: link-only.
    return spdx ? { licence: { spdx, file: licencePath(repo.link, f === files.folder ? dir(f) : null) }, text } : { licence: null, text: null };
  }
  return { licence: null, text: null };
}

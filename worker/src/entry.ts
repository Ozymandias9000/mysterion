// One entry's file: decode and encode, the same rules and the same bytes as internal/library
// entry.go (Decode, Encode). Pure; used by the Worker, the first-load script and the tests.
// The file is the entry's only source of truth; the database stores it as head + body.
import categoryList from "../../prompts/categories.json" with { type: "json" };

export const CATEGORIES: readonly { id: string; name: string; blurb: string }[] = categoryList;
const categoryIds = new Set(CATEGORIES.map((c) => c.id));

export type Engagement = { count: number; metric: string; url: string; date: string };
export type License = { kind: "copied"; spdx: string; file: string } | { kind: "link_only" };
export type Origin = { kind: "seed"; engagement: Engagement; license: License } | { kind: "contributed" };
export type Text =
  | { kind: "pasted" }
  | { kind: "followed"; hash: string; readAt: string; changedAt: string | null; failedAt: string | null }
  | { kind: "withheld" };

export type Entry = {
  id: string;
  title: string;
  author: string;
  summary: string;
  kind: "prompt" | "skill";
  category: string;
  source: string; // "" only for pasted text
  origin: Origin;
  text: Text;
  needsFiles: boolean;
  body: string; // "" exactly when text is withheld
};

export type Decoded = { kind: "ok"; entry: Entry } | { kind: "refused"; reason: string };

const ID = /^[a-z0-9]+(-[a-z0-9]+)*$/;
const HASH = /^sha256:[0-9a-f]{64}$/;
const LICENSE_FILE = /^licenses\/[A-Za-z0-9._-]+\.txt$/;
const RFC3339 = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/;
const KNOWN = new Set(["title", "author", "summary", "kind", "category", "source", "text_hash", "read_at", "text_changed_at", "read_failed_at", "needs_files", "license", "license_file", "engagement_count", "engagement_metric", "engagement_url", "engagement_date"]);

export const isID = (s: string) => s.length > 0 && s.length <= 80 && ID.test(s);

export function httpsURL(s: string): boolean {
  try {
    const u = new URL(s);
    return u.protocol === "https:" && u.host !== "" && !u.username && !u.password && s.length <= 2048;
  } catch {
    return false;
  }
}
const httpURL = (s: string) => {
  try {
    const u = new URL(s);
    return (u.protocol === "https:" || u.protocol === "http:") && u.host !== "";
  } catch {
    return false;
  }
};

/** Splits a file into its front matter lines and body, the way the database stores it. */
export function split(file: string): { head: string; body: string } | null {
  if (!file.startsWith("---\n")) return null;
  const end = file.indexOf("\n---\n", 4);
  if (end < 0) {
    if (file.endsWith("\n---\n")) return { head: file.slice(4, -4), body: "" };
    if (file.endsWith("\n---")) return { head: file.slice(4, -3), body: "" };
    return null;
  }
  return { head: file.slice(4, end + 1), body: file.slice(end + 5) };
}

/** The file again from what split returned; join(split(f)) === f. */
export const join = (head: string, body: string) => "---\n" + head + "---\n" + body;

function unquote(v: string): string | null {
  try {
    const out = JSON.parse(v);
    return typeof out === "string" ? out : null;
  } catch {
    return null;
  }
}

/** Reads the front matter only (cheap: the list needs no body). */
export function fields(head: string): Record<string, string> | string {
  const f: Record<string, string> = {};
  const lines = head.replace(/\n$/, "").split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (line.trim() === "" || line.startsWith("#")) continue;
    const c = line.indexOf(":");
    const k = c < 0 ? "" : line.slice(0, c);
    if (c < 0 || k === "" || k !== k.trim()) return `front matter line ${i + 2} is not \`key: value\``;
    let v = line.slice(c + 1).trim();
    if (v.startsWith('"')) {
      const u = unquote(v);
      if (u === null) return `front matter ${JSON.stringify(k)} has a bad quoted string`;
      v = u;
    }
    if (k in f) return `front matter key ${JSON.stringify(k)} appears twice`;
    f[k] = v;
  }
  return f;
}

/** decode is library.Decode: a file that fits no case is a refusal naming the reason. */
export function decode(id: string, file: string): Decoded {
  const no = (reason: string): Decoded => ({ kind: "refused", reason });
  if (!isID(id)) return no("id must be lowercase letters, digits and dashes");
  const parts = split(file);
  if (!parts) return no("missing or unclosed front matter");
  const f = fields(parts.head);
  if (typeof f === "string") return no(f);
  for (const k of Object.keys(f)) if (!KNOWN.has(k)) return no(`unknown front matter key ${JSON.stringify(k)}`);
  const title = f.title ?? "", author = f.author ?? "", summary = f.summary ?? "", source = f.source ?? "";
  if (!title) return no("title is required");
  if (!author) return no("author is required");
  if ([...author].length > 80) return no("author is longer than 80 characters");
  if (!summary) return no("summary is required");
  if (f.kind !== "prompt" && f.kind !== "skill") return no(`kind must be prompt or skill, got ${JSON.stringify(f.kind ?? "")}`);
  if (!categoryIds.has(f.category ?? "")) return no(`category ${JSON.stringify(f.category ?? "")} is not one of: ${[...categoryIds].join(", ")}`);
  if (source && !httpsURL(source)) return no("source must be an https URL");
  if (f.needs_files !== undefined && f.needs_files !== "true") return no("needs_files must be true or absent");
  const body = parts.body.replace(/^\n+/, "");

  let origin: Origin;
  if (!("engagement_count" in f)) {
    for (const k of ["engagement_metric", "engagement_url", "engagement_date", "license", "license_file"])
      if (k in f) return no(`${k} without engagement_count: a seed needs all engagement fields`);
    origin = { kind: "contributed" };
  } else {
    const n = f.engagement_count;
    if (!/^\d+$/.test(n)) return no("engagement_count must be a whole number");
    const eng = { count: Number(n), metric: f.engagement_metric ?? "", url: f.engagement_url ?? "", date: f.engagement_date ?? "" };
    if (!eng.metric) return no("engagement_metric is required for a seed");
    if (!httpURL(eng.url)) return no("engagement_url must be an http(s) URL");
    if (!/^\d{4}-\d{2}-\d{2}$/.test(eng.date)) return no("engagement_date must be YYYY-MM-DD");
    if (!source) return no("source is required for a seed");
    let license: License;
    const l = f.license ?? "";
    if (l === "") return no("license is required for a seed (an SPDX id or link-only)");
    if (l === "link-only") {
      if (f.license_file) return no("a link-only seed has no license_file");
      license = { kind: "link_only" };
    } else {
      const lf = f.license_file ?? "";
      if (!lf && l !== "CC0-1.0") return no("license_file is required: the licence text must travel with a copied seed");
      if (lf && !LICENSE_FILE.test(lf)) return no("license_file must look like licenses/<name>.txt");
      license = { kind: "copied", spdx: l, file: lf };
    }
    origin = { kind: "seed", engagement: eng, license };
  }
  const base = { id, title, author, summary, kind: f.kind, category: f.category, source, origin, needsFiles: f.needs_files === "true" } as const;
  const hashed = "text_hash" in f;
  if (origin.kind === "seed" && origin.license.kind === "link_only") {
    if (body.trim() !== "" || hashed) return no("a link-only seed keeps no text: empty body, no text_hash");
    return { kind: "ok", entry: { ...base, text: { kind: "withheld" }, body: "" } };
  }
  if (origin.kind === "seed" && !hashed) return no("a copied seed follows its source: text_hash and read_at are required");
  if (body.trim() === "") return no("body is empty");
  if (!hashed) {
    for (const k of ["read_at", "text_changed_at", "read_failed_at"]) if (k in f) return no(`${k} without text_hash`);
    return { kind: "ok", entry: { ...base, text: { kind: "pasted" }, body } };
  }
  if (!source) return no("text_hash without source: a followed entry needs the link it follows");
  if (!HASH.test(f.text_hash)) return no("text_hash must be sha256:<64 hex digits>");
  if (!RFC3339.test(f.read_at ?? "")) return no("read_at must be an RFC 3339 time");
  for (const k of ["read_failed_at", "text_changed_at"]) if (f[k] && !RFC3339.test(f[k])) return no(`${k} must be an RFC 3339 time`);
  return {
    kind: "ok",
    entry: { ...base, text: { kind: "followed", hash: f.text_hash, readAt: f.read_at, changedAt: f.text_changed_at || null, failedAt: f.read_failed_at || null }, body },
  };
}

// quoteIfNeeded matches entry.go: plain when it cannot be misread, else a quoted string.
function quote(v: string): string {
  const plain = v !== "" && v.trim() === v && !v.includes(": ") && !v.includes(" #") && !v.endsWith(":") && !/["\n\t\\]/.test(v) && !"'#:{}[]&*!|>%@`-?,".includes(v[0]);
  return plain ? v : JSON.stringify(v);
}

/** encode is library.Encode: the file for an entry. */
export function encode(e: Entry): string {
  let h = "";
  const kv = (k: string, v: string) => void (v !== "" && (h += `${k}: ${quote(v)}\n`));
  kv("title", e.title);
  kv("author", e.author);
  kv("summary", e.summary);
  kv("kind", e.kind);
  kv("category", e.category);
  kv("source", e.source);
  if (e.text.kind === "followed") {
    kv("text_hash", e.text.hash);
    kv("read_at", e.text.readAt);
    if (e.text.changedAt) kv("text_changed_at", e.text.changedAt);
    if (e.text.failedAt) kv("read_failed_at", e.text.failedAt);
  }
  if (e.needsFiles) kv("needs_files", "true");
  if (e.origin.kind === "seed") {
    const l = e.origin.license;
    if (l.kind === "copied") {
      kv("license", l.spdx);
      kv("license_file", l.file);
    } else kv("license", "link-only");
    const g = e.origin.engagement;
    kv("engagement_count", String(g.count));
    kv("engagement_metric", g.metric);
    kv("engagement_url", g.url);
    kv("engagement_date", g.date);
  }
  const body = e.body === "" ? "" : "\n" + e.body.replace(/\n+$/, "") + "\n";
  return join(h, body);
}

/** What the public list needs of an entry, read from its front matter alone. */
export type Listing = { id: string; title: string; author: string; summary: string; kind: string; category: string; engagement: number; from: string };

export function listing(id: string, head: string): Listing | null {
  const f = fields(head);
  if (typeof f === "string") return null;
  return { id, title: f.title ?? id, author: f.author ?? "", summary: f.summary ?? "", kind: f.kind ?? "prompt", category: f.category ?? "", engagement: Number(f.engagement_count ?? 0), from: f.engagement_url ?? f.author ?? "" };
}

/** Slugify is library.Slugify. */
export function slugify(title: string): string {
  let out = "", dash = false;
  for (const r of title.toLowerCase()) {
    if ((r >= "a" && r <= "z") || (r >= "0" && r <= "9")) {
      out += r;
      dash = false;
    } else if (out.length > 0 && !dash) {
      out += "-";
      dash = true;
    }
    if (out.length >= 60) break;
  }
  return out.replace(/^-+|-+$/g, "");
}

/** The file's sha256 in hex, as the CLI's seed manifest records it. */
export async function sha(file: string): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(file));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

/** The followed text as the file states it; null for pasted or withheld text. */
export type FollowedText = Extract<Text, { kind: "followed" }>;
export const followed = (e: Entry): FollowedText | null => (e.text.kind === "followed" ? e.text : null);

/** The entry with a new followed text (and body, when the text changed). */
export function withText(e: Entry, t: { hash: string; readAt: string; changedAt: string | null; failedAt: string | null; body?: string }): Entry {
  return { ...e, text: { kind: "followed", hash: t.hash, readAt: t.readAt, changedAt: t.changedAt, failedAt: t.failedAt }, body: t.body ?? e.body };
}

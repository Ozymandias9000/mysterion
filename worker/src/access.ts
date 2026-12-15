// Who may use the admin page. Cloudflare Access sits in front of /admin and signs each request
// it lets through (the Cf-Access-Jwt-Assertion header). This Worker serves static assets, so
// Cloudflare does not hand it ctx.access (docs: "the router does not pass ctx.access to the user
// Worker"); it checks the signed token itself, and refuses unless every check passes. A mistake
// in the Access setup, or a missing setting here, therefore refuses rather than lets in.

export type AccessConfig = { team: string; aud: string; emails: readonly string[] };
export type Decision = { kind: "admin"; email: string } | { kind: "refused"; reason: string };

export interface AccessEnv {
  ACCESS_TEAM?: string; // https://<team>.cloudflareaccess.com (http only for a local stand-in)
  ACCESS_AUD?: string; // the Access application's audience tag
  ADMIN_EMAILS?: string; // comma-separated
}

/** The settings, parsed once; any missing one means nobody gets in. */
export function accessConfig(env: AccessEnv): { kind: "ok"; config: AccessConfig } | { kind: "refused"; reason: string } {
  const team = (env.ACCESS_TEAM ?? "").trim().replace(/\/+$/, "");
  const aud = (env.ACCESS_AUD ?? "").trim();
  const emails = (env.ADMIN_EMAILS ?? "").split(",").map((s) => s.trim().toLowerCase()).filter(Boolean);
  if (!/^(https:\/\/[^/\s]+|http:\/\/(127\.0\.0\.1|localhost)(:\d+)?)$/.test(team) || !aud || emails.length === 0) return { kind: "refused", reason: "the admin page is not set up (ACCESS_TEAM, ACCESS_AUD, ADMIN_EMAILS)" };
  return { kind: "ok", config: { team, aud, emails } };
}

/** checkClaims decides on the claims of a token whose signature already checked out. */
export function checkClaims(claims: unknown, cfg: AccessConfig, nowSec: number): Decision {
  if (typeof claims !== "object" || claims === null) return { kind: "refused", reason: "bad token" };
  const c = claims as Record<string, unknown>;
  const auds = Array.isArray(c.aud) ? c.aud : [c.aud];
  if (c.iss !== cfg.team) return { kind: "refused", reason: "token from another Access team" };
  if (!auds.includes(cfg.aud)) return { kind: "refused", reason: "token for another Access application" };
  if (typeof c.exp !== "number" || c.exp <= nowSec) return { kind: "refused", reason: "token expired" };
  if (typeof c.nbf === "number" && c.nbf > nowSec + 60) return { kind: "refused", reason: "token not valid yet" };
  const email = typeof c.email === "string" ? c.email.toLowerCase() : "";
  if (!email) return { kind: "refused", reason: "token carries no email" };
  if (!cfg.emails.includes(email)) return { kind: "refused", reason: "this email may not use the admin page" };
  return { kind: "admin", email };
}

type Jwk = JsonWebKey & { kid?: string };
export type KeySource = (team: string, fresh: boolean) => Promise<Jwk[]>;

const b64url = (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(s.length / 4) * 4, "=")), (c) => c.charCodeAt(0));
const jsonPart = (s: string): unknown => {
  try {
    return JSON.parse(new TextDecoder().decode(b64url(s)));
  } catch {
    return null;
  }
};

/** verify checks the token's RS256 signature against the team's keys, then its claims. */
export async function verify(token: string, cfg: AccessConfig, keys: KeySource, nowSec: number): Promise<Decision> {
  const parts = token.split(".");
  if (parts.length !== 3) return { kind: "refused", reason: "no Access token" };
  const head = jsonPart(parts[0]) as { alg?: string; kid?: string } | null;
  if (!head || head.alg !== "RS256" || !head.kid) return { kind: "refused", reason: "bad token" };
  let key = (await keys(cfg.team, false)).find((k) => k.kid === head.kid);
  if (!key) key = (await keys(cfg.team, true)).find((k) => k.kid === head.kid); // keys rotate
  if (!key) return { kind: "refused", reason: "token signed by an unknown key" };
  let ok = false;
  try {
    const k = await crypto.subtle.importKey("jwk", { kty: key.kty, n: key.n, e: key.e }, { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" }, false, ["verify"]);
    ok = await crypto.subtle.verify("RSASSA-PKCS1-v1_5", k, b64url(parts[2]), new TextEncoder().encode(parts[0] + "." + parts[1]));
  } catch {
    ok = false;
  }
  if (!ok) return { kind: "refused", reason: "bad token signature" };
  return checkClaims(jsonPart(parts[1]), cfg, nowSec);
}

// The team's signing keys, held for an hour per isolate.
let cached: { team: string; at: number; keys: Jwk[] } | null = null;
export const teamKeys: KeySource = async (team, fresh) => {
  if (!fresh && cached && cached.team === team && Date.now() - cached.at < 3600_000) return cached.keys;
  try {
    const r = await fetch(`${team}/cdn-cgi/access/certs`, { signal: AbortSignal.timeout(5000) });
    if (!r.ok) return cached?.team === team ? cached.keys : [];
    const keys = ((await r.json()) as { keys?: Jwk[] }).keys ?? [];
    cached = { team, at: Date.now(), keys };
    return keys;
  } catch {
    return cached?.team === team ? cached.keys : [];
  }
};

/** admin decides one request: the header Access adds, checked in full. */
export async function admin(req: Request, env: AccessEnv, keys: KeySource = teamKeys): Promise<Decision> {
  const cfg = accessConfig(env);
  if (cfg.kind === "refused") return cfg;
  const token = req.headers.get("cf-access-jwt-assertion");
  if (!token) return { kind: "refused", reason: "no Access token" };
  return verify(token, cfg.config, keys, Math.floor(Date.now() / 1000));
}

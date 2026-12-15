// Unit tests for Cloudflare Access verification (fail-closed admin gate).
import { test } from "node:test";
import assert from "node:assert/strict";
import { type AccessEnv, type KeySource, accessConfig, admin, checkClaims, verify } from "../src/access.ts";

const TEAM = "https://nick.cloudflareaccess.com";
const AUD = "aud-tag-123";
const ENV: AccessEnv = { ACCESS_TEAM: TEAM, ACCESS_AUD: AUD, ADMIN_EMAILS: "owner@example.com, other@example.com" };
const NOW = 1_800_000_000;

const b64url = (buf: Uint8Array | string) => {
  const bytes = typeof buf === "string" ? new TextEncoder().encode(buf) : buf;
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
};

async function makeKey(kid: string) {
  const pair = await crypto.subtle.generateKey(
    { name: "RSASSA-PKCS1-v1_5", modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256" },
    true,
    ["sign", "verify"],
  );
  const pub = { ...(await crypto.subtle.exportKey("jwk", pair.publicKey)), kid };
  const sign = async (payload: Record<string, unknown>, alg = "RS256", headerKid = kid) => {
    const h = b64url(JSON.stringify({ alg, kid: headerKid, typ: "JWT" }));
    const p = b64url(JSON.stringify(payload));
    const sig = new Uint8Array(await crypto.subtle.sign("RSASSA-PKCS1-v1_5", pair.privateKey, new TextEncoder().encode(`${h}.${p}`)));
    return `${h}.${p}.${b64url(sig)}`;
  };
  return { pub, sign };
}

test("accessConfig refuses when any setting is missing or invalid", () => {
  assert.equal(accessConfig({}).kind, "refused");
  assert.equal(accessConfig({ ACCESS_TEAM: "http://evil.com", ACCESS_AUD: AUD, ADMIN_EMAILS: "a@b.com" }).kind, "refused");
  assert.equal(accessConfig({ ACCESS_TEAM: TEAM, ACCESS_AUD: "", ADMIN_EMAILS: "a@b.com" }).kind, "refused");
  assert.equal(accessConfig({ ACCESS_TEAM: TEAM, ACCESS_AUD: AUD, ADMIN_EMAILS: " , " }).kind, "refused");
  const ok = accessConfig({ ACCESS_TEAM: "http://127.0.0.1:8789/", ACCESS_AUD: AUD, ADMIN_EMAILS: "Owner@Example.com" });
  assert.equal(ok.kind, "ok");
  if (ok.kind === "ok") {
    assert.equal(ok.config.team, "http://127.0.0.1:8789");
    assert.deepEqual(ok.config.emails, ["owner@example.com"]);
  }
});

test("admin refuses requests without an Access identity header", async () => {
  const req = new Request("https://mysterion.workers.dev/admin/api/state");
  const res = await admin(req, ENV, async () => []);
  assert.equal(res.kind, "refused");
  if (res.kind === "refused") assert.match(res.reason, /no Access token/);
});

test("verify accepts a properly signed Access token for an allowed email", async () => {
  const k = await makeKey("k1");
  const cfg = accessConfig(ENV);
  assert.equal(cfg.kind, "ok");
  if (cfg.kind !== "ok") return;
  const tok = await k.sign({ iss: TEAM, aud: [AUD], exp: NOW + 600, nbf: NOW - 10, email: "Owner@Example.com" });
  const keys: KeySource = async () => [k.pub];
  assert.deepEqual(await verify(tok, cfg.config, keys, NOW), { kind: "admin", email: "owner@example.com" });
});

test("verify refuses bad signatures, unknown keys, wrong claims, and disallowed emails", async () => {
  const k1 = await makeKey("k1");
  const k2 = await makeKey("k2");
  const cfg = accessConfig(ENV);
  if (cfg.kind !== "ok") throw new Error("expected ok");
  const keys: KeySource = async () => [k1.pub];

  // Signed by k2 claiming kid k1 -> bad signature
  const forged = await k2.sign({ iss: TEAM, aud: [AUD], exp: NOW + 600, email: "owner@example.com" }, "RS256", "k1");
  assert.equal((await verify(forged, cfg.config, keys, NOW)).kind, "refused");

  // Unknown kid -> refused
  const unknown = await k2.sign({ iss: TEAM, aud: [AUD], exp: NOW + 600, email: "owner@example.com" });
  assert.equal((await verify(unknown, cfg.config, keys, NOW)).kind, "refused");

  // Disallowed email -> refused
  const wrongEmail = await k1.sign({ iss: TEAM, aud: [AUD], exp: NOW + 600, email: "stranger@example.com" });
  const r = await verify(wrongEmail, cfg.config, keys, NOW);
  assert.equal(r.kind, "refused");

  // Expired, wrong aud, wrong iss, future nbf
  assert.equal(checkClaims({ iss: TEAM, aud: [AUD], exp: NOW - 1, email: "owner@example.com" }, cfg.config, NOW).kind, "refused");
  assert.equal(checkClaims({ iss: TEAM, aud: ["other"], exp: NOW + 600, email: "owner@example.com" }, cfg.config, NOW).kind, "refused");
  assert.equal(checkClaims({ iss: "https://other.cloudflareaccess.com", aud: [AUD], exp: NOW + 600, email: "owner@example.com" }, cfg.config, NOW).kind, "refused");
  assert.equal(checkClaims({ iss: TEAM, aud: [AUD], exp: NOW + 600, nbf: NOW + 120, email: "owner@example.com" }, cfg.config, NOW).kind, "refused");
});

test("verify refreshes keys on rotation when kid is not in cache", async () => {
  const k1 = await makeKey("k1");
  const k2 = await makeKey("k2");
  const cfg = accessConfig(ENV);
  if (cfg.kind !== "ok") throw new Error("expected ok");
  const tok = await k2.sign({ iss: TEAM, aud: [AUD], exp: NOW + 600, email: "owner@example.com" });
  const keys: KeySource = async (_team, fresh) => (fresh ? [k1.pub, k2.pub] : [k1.pub]);
  assert.deepEqual(await verify(tok, cfg.config, keys, NOW), { kind: "admin", email: "owner@example.com" });
});

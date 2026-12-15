// Vote honesty test. Starts `wrangler dev` on a fresh local D1, then 20 simulated browsers
// (each its own random id and IP address, all at the same time) send 1,000 votes, mixed across prompts and
// heavily repeated. A browser that is rate limited (HTTP 429) waits and retries, as the page
// lets a person do. Passes only if every tally equals the number of distinct browsers that
// voted for that prompt: exactly one vote per browser per prompt.
// Usage: node scripts/vote-test.mjs   (run from worker/, after scripts/build.mjs)
import { spawn, execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { randomUUID } from "node:crypto";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const wrangler = join(root, "node_modules", ".bin", "wrangler");
const persist = mkdtempSync(join(tmpdir(), "mysterion-vote-test-"));
const port = 8790 + Math.floor(Math.random() * 200);
const base = `http://127.0.0.1:${port}`;
const env = { ...process.env, WRANGLER_SEND_METRICS: "false", CI: "1" };

const BROWSERS = 20;
const VOTES = 1000;

const catalog = readFileSync(join(root, "src", "generated", "catalog.ts"), "utf8");
const ids = JSON.parse(catalog.match(/PROMPT_IDS[^=]*= (\[.*?\]);/s)[1]);
if (ids.length < 5) throw new Error("need at least 5 prompts in the catalog");
const prompts = ids.slice(0, 12);

execFileSync(wrangler, ["d1", "migrations", "apply", "mysterion", "--local", "--persist-to", persist], { cwd: root, env, stdio: "ignore" });
// Cloudflare's public always-pass Turnstile test secret, so the test needs no .dev.vars.
const vars = ["--var", "TURNSTILE_SECRET:1x0000000000000000000000000000000AA", "--var", "VOTER_SALT:vote-test"];
const dev = spawn(wrangler, ["dev", "--port", String(port), "--ip", "127.0.0.1", "--persist-to", persist, ...vars], { cwd: root, env, stdio: ["ignore", "pipe", "pipe"] });
let devLog = "";
dev.stdout.on("data", (d) => (devLog += d));
dev.stderr.on("data", (d) => (devLog += d));

async function waitUp() {
  for (let i = 0; i < 120; i++) {
    try {
      const r = await fetch(base + "/api/votes", { signal: AbortSignal.timeout(2000) });
      if (r.ok) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error("wrangler dev did not start:\n" + devLog);
}

// Plan 1,000 votes: each browser picks prompts from a small favourite set, so most votes repeat.
// mulberry32: small, seeded, and well mixed in its low bits (a plain LCG modulo a small n is not).
let seed = 42;
const rand = (n) => {
  let t = (seed = (seed + 0x6d2b79f5) | 0);
  t = Math.imul(t ^ (t >>> 15), t | 1);
  t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
  return (((t ^ (t >>> 14)) >>> 0) % n);
};
const browsers = Array.from({ length: BROWSERS }, (_, i) => ({
  id: randomUUID(),
  ip: `203.0.113.${i + 1}`,
  favourites: Array.from({ length: 2 + rand(5) }, () => prompts[rand(prompts.length)]),
}));
const plan = Array.from({ length: VOTES }, () => {
  const b = browsers[rand(BROWSERS)];
  return { b, prompt: b.favourites[rand(b.favourites.length)] };
});

const stats = { sent: 0, accepted: 0, counted: 0, rateLimited: 0, other: 0 };
async function send({ b, prompt }) {
  for (;;) {
    stats.sent++;
    const r = await fetch(base + "/api/votes", {
      method: "POST",
      headers: { "content-type": "application/json", "cf-connecting-ip": b.ip },
      // Cloudflare's always-pass Turnstile test token, matching the test secret above.
      body: JSON.stringify({ prompt, voter: b.id, token: "XXXX.DUMMY.TOKEN.XXXX" }),
    });
    const out = await r.json();
    if (r.status === 429) {
      stats.rateLimited++;
      await new Promise((res) => setTimeout(res, 2000 + rand(3000)));
      continue;
    }
    if (r.status !== 200) {
      stats.other++;
      throw new Error(`unexpected ${r.status}: ${JSON.stringify(out)}`);
    }
    stats.accepted++;
    if (out.counted) stats.counted++;
    return;
  }
}

let failed = false;
try {
  await waitUp();
  const t0 = Date.now();
  // Each browser sends its own votes one after another, as a person clicking would; the 20
  // browsers run at the same time, so votes for the same prompt race each other.
  const progress = setInterval(() => console.error(`sent ${stats.sent}, accepted ${stats.accepted}, 429s ${stats.rateLimited}`), 10000);
  await Promise.all(
    browsers.map(async (b) => {
      for (const v of plan.filter((v) => v.b === b)) await send(v);
    }),
  );
  clearInterval(progress);
  const seconds = ((Date.now() - t0) / 1000).toFixed(1);

  const expected = {};
  const pairs = new Set();
  for (const { b, prompt } of plan) pairs.add(b.id + "|" + prompt);
  for (const p of pairs) {
    const prompt = p.split("|")[1];
    expected[prompt] = (expected[prompt] || 0) + 1;
  }
  const rows = JSON.parse(
    execFileSync(wrangler, ["d1", "execute", "mysterion", "--local", "--persist-to", persist, "--json", "--command",
      "SELECT t.prompt_id, t.count, (SELECT COUNT(*) FROM votes v WHERE v.prompt_id = t.prompt_id) AS rows FROM tallies t"], { cwd: root, env }).toString(),
  )[0].results;
  const actual = Object.fromEntries(rows.map((r) => [r.prompt_id, r.count]));
  const api = {};
  for (const p of Object.keys(expected)) api[p] = (await (await fetch(`${base}/api/votes?id=${p}`)).json()).count;

  console.log(`browsers ${BROWSERS}, planned votes ${VOTES}, distinct browser×prompt pairs ${pairs.size}, wall ${seconds}s`);
  console.log(`requests sent ${stats.sent} (429 rate limited ${stats.rateLimited}), accepted ${stats.accepted}, counted ${stats.counted}`);
  console.log("prompt".padEnd(44), "expected", "tally", "api", "rows");
  for (const p of Object.keys({ ...expected, ...actual }).sort()) {
    const row = rows.find((r) => r.prompt_id === p);
    const ok = expected[p] === actual[p] && actual[p] === api[p] && row?.rows === actual[p];
    if (!ok) failed = true;
    console.log(p.padEnd(44), String(expected[p] ?? 0).padStart(8), String(actual[p] ?? 0).padStart(5), String(api[p] ?? "-").padStart(4), String(row?.rows ?? 0).padStart(4), ok ? "" : "MISMATCH");
  }
  if (stats.counted !== pairs.size) {
    failed = true;
    console.log(`MISMATCH: ${stats.counted} responses said counted, expected ${pairs.size}`);
  }
  const total = Object.values(actual).reduce((a, b) => a + b, 0);
  console.log(failed ? "FAIL" : `PASS: total ${total} = one vote per browser per prompt (${pairs.size} pairs)`);
} catch (e) {
  failed = true;
  console.error(e);
} finally {
  dev.kill("SIGTERM");
  rmSync(persist, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);

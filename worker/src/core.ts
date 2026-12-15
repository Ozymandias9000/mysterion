// Functional core: pure decisions over facts the shell passes in. No I/O here.

import { CATEGORIES, isID } from "./entry.ts";

const categories = new Set<string>(CATEGORIES.map((c) => c.id));

/** Who is voting, decided once per request. */
export type Voter =
  | { kind: "browser"; browserId: string; token: string } // must still pass Turnstile
  | { kind: "address" } // no token: one vote per IP address per prompt
  | { kind: "invalid"; reason: string };

// Whether the prompt is listed is the shell's question (the entries table); an id that cannot
// be one is refused here.
export type VoteRequest =
  | { kind: "ok"; prompt: string; voter: Exclude<Voter, { kind: "invalid" }> }
  | { kind: "unknown_prompt" }
  | { kind: "bad_request"; reason: string };

const BROWSER_ID = /^[A-Za-z0-9-]{16,64}$/;

export function parseVote(body: unknown): VoteRequest {
  if (typeof body !== "object" || body === null) return { kind: "bad_request", reason: "body must be JSON" };
  const b = body as Record<string, unknown>;
  if (typeof b.prompt !== "string") return { kind: "bad_request", reason: "prompt is required" };
  if (!isID(b.prompt)) return { kind: "unknown_prompt" };
  const voter = decideVoter(b.voter, b.token);
  if (voter.kind === "invalid") return { kind: "bad_request", reason: voter.reason };
  return { kind: "ok", prompt: b.prompt, voter };
}

export function decideVoter(voter: unknown, token: unknown): Voter {
  if (token === undefined || token === null || token === "") {
    return voter === undefined || voter === null || voter === ""
      ? { kind: "address" }
      : { kind: "invalid", reason: "a browser vote needs a bot-check token" };
  }
  if (typeof token !== "string" || token.length > 4096) return { kind: "invalid", reason: "bad token" };
  if (typeof voter !== "string" || !BROWSER_ID.test(voter)) return { kind: "invalid", reason: "bad voter id" };
  return { kind: "browser", browserId: voter, token };
}

export type Submission = {
  title: string;
  author: string;
  summary: string;
  kind: "prompt" | "skill";
  category: string;
  source: string;
  body: string;
};

export type SubmissionRequest =
  | { kind: "ok"; submission: Submission; token: string }
  | { kind: "bad_request"; reason: string };

const LIMITS = { title: 120, author: 80, summary: 280, source: 500, body: 20000 };

export function parseSubmission(body: unknown): SubmissionRequest {
  if (typeof body !== "object" || body === null) return { kind: "bad_request", reason: "body must be JSON" };
  const b = body as Record<string, unknown>;
  const str = (k: string) => (typeof b[k] === "string" ? (b[k] as string).trim() : "");
  const s: Submission = {
    title: str("title"),
    author: str("author"),
    summary: str("summary"),
    kind: str("kind") === "skill" ? "skill" : "prompt",
    category: str("category"),
    source: str("source"),
    body: typeof b.body === "string" ? b.body.replace(/\r\n/g, "\n").trim() : "",
  };
  // No token: a submission from the CLI (`mysterion submit`). Like a CLI vote it skips the bot
  // check and is held to the per-address rate limit; every submission waits for the owner.
  const token = str("token");
  if (!s.title || s.title.length > LIMITS.title) return { kind: "bad_request", reason: `title is required (at most ${LIMITS.title} characters)` };
  if (!s.author || s.author.length > LIMITS.author) return { kind: "bad_request", reason: `author is required (at most ${LIMITS.author} characters)` };
  if (!s.summary || s.summary.length > LIMITS.summary) return { kind: "bad_request", reason: `summary is required (at most ${LIMITS.summary} characters)` };
  if (!categories.has(s.category)) return { kind: "bad_request", reason: "pick one of the categories" };
  if (s.source && (!/^https:\/\/\S+$/.test(s.source) || s.source.length > LIMITS.source)) return { kind: "bad_request", reason: "the link must start with https://" };
  if (!s.body && !s.source) return { kind: "bad_request", reason: "give a link to the prompt, or paste it" };
  if (s.body.length > LIMITS.body) return { kind: "bad_request", reason: `the pasted prompt is at most ${LIMITS.body} characters` };
  if (/[\r\n]/.test(s.title + s.author + s.summary)) return { kind: "bad_request", reason: "title, author and summary are one line each" };
  return { kind: "ok", submission: s, token };
}

/** Constant-time string comparison for the owner token. */
export function sameSecret(a: string, b: string): boolean {
  if (!a || !b || a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}

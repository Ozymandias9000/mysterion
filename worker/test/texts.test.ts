// Unit tests for the pure parts of followed texts and the markdown renderer.
// Run: node --test test/   (from worker/)
import { test } from "node:test";
import assert from "node:assert/strict";
import { type Current, type TextRow, afterRead, approveHeld, bodyOf, followable, rawURL, rejectHeld, textHash } from "../src/texts.ts";
import { renderMarkdown } from "../static/markdown.js";

const T0 = "2026-12-11T00:00:00Z", T1 = "2026-12-12T00:00:00Z", T2 = "2026-12-13T00:00:00Z";
const cur = (hash = "h0", failedAt: string | null = null): Current => ({ hash, readAt: T0, changedAt: null, failedAt });
const ok = (body: string, hash: string) => ({ kind: "ok" as const, body, hash });
const hold = () => ({ kind: "hold" as const }); // the dormant hold-for-approval rule

test("followable: https only, no credentials", () => {
  assert.equal(followable("https://example.com/a.md"), true);
  assert.equal(followable("http://example.com/a.md"), false);
  assert.equal(followable("https://u:p@example.com/a.md"), false);
  assert.equal(followable("javascript:alert(1)"), false);
  assert.equal(followable("https://x.com/" + "a".repeat(2100)), false);
});

test("rawURL maps GitHub blob links", () => {
  assert.equal(rawURL("https://github.com/o/r/blob/HEAD/s/SKILL.md"), "https://raw.githubusercontent.com/o/r/HEAD/s/SKILL.md");
  assert.equal(rawURL("https://example.com/a.md"), "https://example.com/a.md");
});

test("bodyOf drops front matter and normalises line endings", () => {
  assert.equal(bodyOf("---\r\nname: x\r\n---\r\n\r\n# T\r\nbody\r\n"), "# T\nbody");
  assert.equal(bodyOf("---\nname: x\n---\n\n"), null);
});

test("textHash matches Go's library.TextHash (blank lines at the ends ignored)", async () => {
  assert.equal(await textHash("\n\nhello\n"), await textHash("hello"));
  assert.match(await textHash("hello"), /^sha256:[0-9a-f]{64}$/);
  assert.equal(await textHash("hello"), "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824");
});

test("same text: unchanged, held change cleared", () => {
  const prev = afterRead(null, "a", cur(), ok("new", "h1"), 3, T0, hold).row;
  assert.equal(prev.held_hash, "h1");
  const { row, text, outcome } = afterRead(prev, "a", cur(), ok("old", "h0"), 3, T1);
  assert.equal(outcome, "unchanged");
  assert.equal(row.held_hash, null);
  assert.equal(text, null);
  assert.equal(row.checked_at, T1);
});

test("changed text after votes: adopted at once (the owner's rule), votes untouched", () => {
  const { text, outcome } = afterRead(null, "a", cur(), ok("new", "h1"), 5, T1);
  assert.equal(outcome, "adopted");
  assert.equal(text?.hash, "h1");
  assert.equal(text?.body, "new");
  assert.equal(text?.changedAt, T1);
});

test("changed text, no votes: adopted at once", () => {
  const { text, outcome } = afterRead(null, "a", cur(), ok("new", "h1"), 0, T1);
  assert.equal(outcome, "adopted");
  assert.deepEqual([text?.hash, text?.body, text?.readAt, text?.changedAt], ["h1", "new", T1, T1]);
});

test("hold rule: changed text held for the owner, live copy kept", () => {
  const { row, text, outcome } = afterRead(null, "a", cur(), ok("new", "h1"), 2, T1, hold);
  assert.equal(outcome, "held");
  assert.equal(text, null);
  assert.deepEqual([row.held_hash, row.held_body, row.held_read_at], ["h1", "new", T1]);
  // Read again later: still held, first-seen time kept.
  const again = afterRead(row, "a", cur(), ok("new", "h1"), 2, T2, hold).row;
  assert.equal(again.held_read_at, T1);
});

test("failed read keeps the last good copy and says when", () => {
  const { row, text, outcome } = afterRead(null, "a", cur("h1"), { kind: "failed", error: "answered 404" }, 0, T2);
  assert.equal(outcome, "failed");
  assert.equal(row.error, "answered 404");
  assert.equal(text?.failedAt, T2);
  assert.equal(text?.hash, "h1");
  // A good read afterwards clears the failure.
  const back = afterRead(row, "a", cur("h1", T2), ok("new", "h1"), 0, T2);
  assert.equal(back.row.error, null);
  assert.equal(back.text?.failedAt, null);
});

test("owner approves or turns down a held change", () => {
  const held = afterRead(null, "a", cur(), ok("new", "h1"), 2, T1, hold).row as TextRow;
  const yes = approveHeld(held)!;
  assert.deepEqual([yes.text.hash, yes.text.body, yes.row.held_hash], ["h1", "new", null]);
  const no = rejectHeld(held)!;
  assert.deepEqual([no.held_hash, no.dismissed_hash], [null, "h1"]);
  // A turned-down version is not held again; a newer one is.
  assert.equal(afterRead(no, "a", cur(), ok("new", "h1"), 2, T2).outcome, "pinned");
  assert.equal(afterRead(no, "a", cur(), ok("newer", "h2"), 2, T2, hold).outcome, "held");
  assert.equal(approveHeld(no), null);
  assert.equal(rejectHeld(no), null);
});

test("renderMarkdown: raw HTML escaped, only http(s) links, rel noopener", () => {
  const html = renderMarkdown("T", [
    "<script>alert(1)</script>",
    "",
    "[x](javascript:alert(1)) [y](https://e.com) <img src=x onerror=alert(1)>",
    "",
    "![pic](https://e.com/p.png)",
  ].join("\n"));
  assert.doesNotMatch(html, /<script|<img|onerror=alert\(1\)>|href="javascript/i);
  assert.match(html, /&lt;script&gt;/);
  assert.match(html, /<a href="https:\/\/e\.com" rel="[^"]*noopener[^"]*">y<\/a>/);
});

test("renderMarkdown drops a first heading that repeats the title", () => {
  assert.doesNotMatch(renderMarkdown("Code Review", "# Code review\n\nText"), /<h1/);
  assert.match(renderMarkdown("Code Review", "# Something else\n\nText"), /<h1/);
});

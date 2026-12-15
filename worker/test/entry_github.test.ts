// Unit tests for entry encoding/decoding and GitHub import rules.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decode, encode } from "../src/entry.ts";
import { findFiles, licenceFiles, needsFiles, parseLink, spdxOf } from "../src/github.ts";

test("entry encode/decode round-trips seed followed and link-only entries", () => {
  const followed = encode({
    id: "demo-skill",
    title: "Demo Skill",
    author: "Alice",
    summary: "Reviews code carefully",
    kind: "skill",
    category: "review",
    source: "https://github.com/alice/skills/blob/main/demo/SKILL.md",
    origin: {
      kind: "seed",
      engagement: { count: 42, metric: "GitHub stars", url: "https://github.com/alice/skills", date: "2026-12-11" },
      license: { kind: "copied", spdx: "MIT", file: "licenses/alice__skills.txt" },
    },
    text: { kind: "followed", hash: "sha256:" + "a".repeat(64), readAt: "2026-12-11T00:00:00Z", changedAt: null, failedAt: null },
    needsFiles: true,
    body: "Do a careful review.",
  });
  const d = decode("demo-skill", followed);
  assert.equal(d.kind, "ok");
  if (d.kind === "ok") {
    assert.equal(d.entry.title, "Demo Skill");
    assert.equal(d.entry.needsFiles, true);
    assert.equal(d.entry.text.kind, "followed");
    assert.equal(d.entry.origin.kind, "seed");
  }

  const linkOnly = encode({
    id: "unlicensed-skill",
    title: "Unlicensed",
    author: "Bob",
    summary: "No licence present",
    kind: "skill",
    category: "coding",
    source: "https://github.com/bob/skills/blob/main/SKILL.md",
    origin: {
      kind: "seed",
      engagement: { count: 10, metric: "GitHub stars", url: "https://github.com/bob/skills", date: "2026-12-11" },
      license: { kind: "link_only" },
    },
    text: { kind: "withheld" },
    needsFiles: false,
    body: "",
  });
  const d2 = decode("unlicensed-skill", linkOnly);
  assert.equal(d2.kind, "ok");
  if (d2.kind === "ok") {
    assert.equal(d2.entry.text.kind, "withheld");
    assert.equal(d2.entry.body, "");
  }
});

test("parseLink accepts repo, tree folder, and blob file links and refuses others", () => {
  const repo = parseLink("https://github.com/owner/repo");
  assert.equal(repo.kind, "ok");
  if (repo.kind === "ok") assert.deepEqual(repo.link, { owner: "owner", repo: "repo", ref: null, path: "", file: false });

  const folder = parseLink("https://github.com/owner/repo/tree/main/skills/sub");
  assert.equal(folder.kind, "ok");
  if (folder.kind === "ok") assert.deepEqual(folder.link, { owner: "owner", repo: "repo", ref: "main", path: "skills/sub", file: false });

  const file = parseLink("https://github.com/owner/repo/blob/main/skills/a/SKILL.md");
  assert.equal(file.kind, "ok");
  if (file.kind === "ok") assert.deepEqual(file.link, { owner: "owner", repo: "repo", ref: "main", path: "skills/a/SKILL.md", file: true });

  assert.equal(parseLink("http://github.com/owner/repo").kind, "refused");
  assert.equal(parseLink("https://gitlab.com/owner/repo").kind, "refused");
  assert.equal(parseLink("https://github.com/owner/repo/issues/1").kind, "refused");
});

test("findFiles prefers SKILL.md, skips docs/tests, and handles single-file links", () => {
  const tree = [
    { path: "README.md", type: "blob" },
    { path: "skills/one/SKILL.md", type: "blob" },
    { path: "skills/one/helper.sh", type: "blob" },
    { path: "tests/fake/SKILL.md", type: "blob" },
    { path: "notes.md", type: "blob" },
  ];
  assert.deepEqual(findFiles(tree, { owner: "o", repo: "r", ref: "main", path: "", file: false }), ["skills/one/SKILL.md"]);
  assert.deepEqual(findFiles([{ path: "README.md", type: "blob" }, { path: "review.md", type: "blob" }], { owner: "o", repo: "r", ref: "main", path: "", file: false }), ["review.md"]);
  assert.deepEqual(findFiles(tree, { owner: "o", repo: "r", ref: "main", path: "notes.md", file: true }), ["notes.md"]);
});

test("licenceFiles, spdxOf, and needsFiles follow seed rules", () => {
  const tree = [
    { path: "LICENSE", type: "blob" },
    { path: "skills/one/SKILL.md", type: "blob" },
    { path: "skills/one/scripts/check.py", type: "blob" },
    { path: "skills/one/LICENSE.txt", type: "blob" },
  ];
  assert.deepEqual(licenceFiles(tree, "skills/one/SKILL.md"), { folder: "skills/one/LICENSE.txt", root: "LICENSE" });
  assert.equal(spdxOf("MIT License\nPermission is hereby granted, free of charge"), "MIT");
  assert.equal(spdxOf("Apache License\nVersion 2.0"), "Apache-2.0");
  assert.equal(spdxOf("All rights reserved."), null);

  assert.equal(needsFiles(tree, "skills/one/SKILL.md", "Run scripts/check.py before finishing."), true);
  assert.equal(needsFiles(tree, "skills/one/SKILL.md", "Just think carefully about edge cases."), false);
});

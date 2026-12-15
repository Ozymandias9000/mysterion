---
title: Slop editor
author: DannyMac180
summary: Route a writing piece to the right slop-editor stage.
kind: skill
category: writing
source: https://github.com/DannyMac180/skills/blob/HEAD/slop-editor/skills/slop-editor/SKILL.md
text_hash: sha256:a6c01065518d2534fcf0145d8792efa1a14cc6d864e42f283eefbec8d092fcc8
read_at: 2026-12-11T19:32:16Z
license: MIT
license_file: licenses/DannyMac180__skills.txt
engagement_count: 1090
engagement_metric: GitHub stars on DannyMac180/skills
engagement_url: https://github.com/DannyMac180/skills
engagement_date: 2026-12-11
---

# Slop Editor

Route a writing piece to its next skill. Output only the detected stage and the exact command to invoke next, then stop.

1. **Short-form check.** If the user is working on a tweet, Substack Note, or short post (under ~250 words), point them to `/slop-short` (with `/slop-variations` and `/slop-play` for follow-up line craft) and stop.
2. **Long-form trail.** Inspect the working directory (or the path after `/slop-editor`) for `brief.md`, `outline.md`, `draft.md`, and `edits/`.
3. **Route by state:**
   - Neither `brief.md` nor `draft.md` → `/slop-think` (clarify claim, audience, and outcome).
   - `brief.md`, no `outline.md` → `/slop-outline` (compare 3–4 structural skeletons).
   - `outline.md`, no `draft.md` → **Human-only Stage 3.** Tell the user to close the chat, write a fast throwaway *"Screw you, [editor]"* draft into `draft.md` themselves, and return in a fresh session with `/slop-cold-read`.
   - `draft.md` exists → list the Stage 4–5 toolkit (noting any existing files in `edits/`):
     - `/slop-cold-read` — fresh-context first-reader critique
     - `/slop-cut` — Stephen King `-10%` trim
     - `/slop-variations` — 5 structural rewrites of one clunky passage
     - `/slop-play` — playful craft lenses on key moments

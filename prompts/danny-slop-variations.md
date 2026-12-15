---
title: Slop variations
author: DannyMac180
summary: Generate five distinct variations of one clunky sentence or paragraph.
kind: skill
category: writing
source: https://github.com/DannyMac180/skills/blob/HEAD/slop-editor/skills/slop-variations/SKILL.md
text_hash: sha256:835102a581b67ea084a7782115e9c27cf2f328bf61c4c1fe87ccc93a6f592be0
read_at: 2026-12-11T19:32:16Z
license: MIT
license_file: licenses/DannyMac180__skills.txt
engagement_count: 1090
engagement_metric: GitHub stars on DannyMac180/skills
engagement_url: https://github.com/DannyMac180/skills
engagement_date: 2026-12-11
---

# Slop Variations

Support the *"read, fix, read again"* loop by generating five structurally distinct alternatives for one flagged passage. Vary only that passage; leave `draft.md` untouched until the user asks to apply a choice.

1. **Identify the passage.** Take the quoted sentence/paragraph or line range after `/slop-variations`, plus any note on what feels off. If none was given, ask for the exact passage in one line and stop.
2. **Match local voice.** If `draft.md` (or the named file) is present, read 1–2 surrounding paragraphs solely to match voice, tense, and continuity.
3. **Write 5 distinct structural moves.** Prefix each with its move label:
   1. **Sharper / shorter** — strip to the load-bearing verb and noun.
   2. **Inverted order** — lead with the punchline or tension.
   3. **Concrete / sensory** — ground abstract phrasing in a specific image or action.
   4. **Spoken cadence** — how you'd say it aloud across a table.
   5. **Rhythmic contrast** — re-pace or split the syntax to shift momentum.
4. **Stop for the author.** Let the user pick, blend, or ask for another round.

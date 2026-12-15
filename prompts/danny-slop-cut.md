---
title: Slop cut
author: DannyMac180
summary: Audit a draft against Stephen King's -10% rule, flagging hedges, filler, and dead weight.
kind: skill
category: writing
source: https://github.com/DannyMac180/skills/blob/HEAD/slop-editor/skills/slop-cut/SKILL.md
text_hash: sha256:315ff0a033333a7b8898125fb971ccd54ecf3952c98c1cef8cdbbd00cf385612
read_at: 2026-12-11T19:32:16Z
license: MIT
license_file: licenses/DannyMac180__skills.txt
engagement_count: 1090
engagement_metric: GitHub stars on DannyMac180/skills
engagement_url: https://github.com/DannyMac180/skills
engagement_date: 2026-12-11
---

# Slop Cut

Apply Stephen King's formula (**2nd draft = 1st draft − 10%**). Output an audit and cut list; leave `draft.md` untouched until the user approves specific cuts.

1. **Measure.** Read `draft.md` (or the given file/pasted text), count exact words, and state the target up front:
   `Current: N words | Cut target (10%): ≥ M words | Goal: ≤ N − M words`
2. **Audit exhaustively across four classes.** Account for every hit across the full draft with paragraph/line and short quote:
   - **Hedges:** *"I think", "I believe", "somewhat", "arguably", "sort of", "kind of", "it seems", "perhaps"*.
   - **Weak intensifiers:** *"very", "really", "actually", "just", "quite", "literally", "basically"*.
   - **Announcer sentences:** Meta-sentences that merely announce what comes next (*"In this section..."*, *"Here's the thing:"*).
   - **Low-signal weight:** Throat-clearing openings, redundant clauses, or paragraphs repeating a landed point.
3. **Deliver the cut list.** Format each item as `Location | Original → Cut/Tightened | −X words`, ordered by highest word savings first.
4. **Verify the sum.** Total the savings at the bottom and confirm `total ≥ 10%`. If short, dig deeper for structural cuts before finishing.
5. **Hand off.** Offer to save the report to `edits/cut-list.md` or apply only the cuts the user selects.

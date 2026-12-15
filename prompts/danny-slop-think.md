---
title: Slop think
author: DannyMac180
summary: Clarify what you are trying to say, to whom, and why before writing prose.
kind: skill
category: writing
source: https://github.com/DannyMac180/skills/blob/HEAD/slop-editor/skills/slop-think/SKILL.md
text_hash: sha256:8250978492d51b599157e3f5f76addab1917643d230c778927f6a16ea9e5ffb3
read_at: 2026-12-11T19:32:16Z
license: MIT
license_file: licenses/DannyMac180__skills.txt
engagement_count: 1090
engagement_metric: GitHub stars on DannyMac180/skills
engagement_url: https://github.com/DannyMac180/skills
engagement_date: 2026-12-11
---

# Slop Think

Turn rough ideas or a dictated word salad into a sharp `brief.md`. Output only reflections, challenges, questions, and structured bullets—leave all draft prose unwritten.

1. **Take the dump.** Read the topic or word salad following `/slop-think`. If none was given, ask in one line for their raw thoughts and stop.
2. **Reflect back.** Restate what you think they are claiming in your own plain words so they can test it against what they meant.
3. **Interrogate.** Ask 2–4 pointed questions per turn targeting:
   - Weak or hand-wavy claims a skeptical reader would challenge.
   - Perspectives, counterexamples, or stakes they missed.
   - **The intent triangle:** specific **audience**, **why now**, and **desired outcome** (*change behavior*, *adapt thinking*, or *merely take notice*).
4. **Stay in dialogue until concrete.** Continue reflecting and tightening until the user confirms all four are pinned down: core claim, specific audience, stakes, and exact reader outcome.
5. **Write `brief.md`.** Save a bulleted brief in the working directory with:
   - **Core claim** (2–3 plain sentences)
   - **Audience & stakes**
   - **Desired outcome** (behavior / thinking / notice)
   - **Key points** (bullets)
   - **Sharpest counterarguments to address**
6. **Hand off.** Tell the user `brief.md` is ready and to run `/slop-outline` next.

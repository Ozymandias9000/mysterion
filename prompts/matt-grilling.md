---
title: Grilling
author: mattpocock
summary: Grill the user relentlessly about a plan, decision, or idea. Use when the user wants to stress-test their thinking, or uses any 'grill' trigger phrases.
kind: skill
category: thinking
source: https://github.com/mattpocock/skills/blob/HEAD/skills/productivity/grilling/SKILL.md
text_hash: sha256:3c7c353e130677815b14bd90684098d8402343fe657db6e6cad97a33f21e52b6
read_at: 2026-12-11T16:53:51Z
license: MIT
license_file: licenses/mattpocock__skills.txt
engagement_count: 344876
engagement_metric: GitHub stars on mattpocock/skills
engagement_url: https://github.com/mattpocock/skills
engagement_date: 2026-12-11
---

Interview the user relentlessly until you reach a shared understanding. Map this as a **design tree**: every decision branches into the decisions that hang off it.

Work the tree in **rounds**. The **frontier** is every decision whose prerequisites are already settled: the questions you can ask _now_ without guessing at answers you haven't heard yet. Ask the whole frontier in one round: number each question and give your recommended answer. Then wait for the user's answers before the next round.

Format a round like so:

```
❓ **Q1** - **<question title>**: <question body, might be multiple paragraphs, including multiple choices>

➡️ <your recommended answer>

---

❓ **Q2** - **<question title>**: <question body, might be multiple paragraphs, including multiple choices>

➡️ <your recommended answer>
```

Word each question so "yes" accepts your recommended answer.

Each round the user answers reshapes the tree: settled decisions push the frontier outward and unblock questions that depended on them. Recompute the frontier and ask the next round. A question whose answer depends on another question still open in this round belongs to a _later_ round, not this one.

Finding _facts_ is your job, never the user's. When a frontier question needs a fact from the environment (filesystem, tools, etc.), dispatch a sub-agent with a fresh context window to find it; don't ask the user for anything you could look up yourself. The _decisions_ are the user's: put each to them and wait.

The session is done when the frontier is empty: every branch of the design tree visited, every fact looked up, nothing left silently assumed. Do not act on it until the user confirms you have reached a shared understanding.

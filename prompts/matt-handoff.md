---
title: Handoff
author: mattpocock
summary: Compact the current conversation into a handoff document for another agent to pick up.
kind: skill
category: agents
source: https://github.com/mattpocock/skills/blob/HEAD/skills/productivity/handoff/SKILL.md
text_hash: sha256:06be6feba39bbeb0ba9e7bba888264732d2ab70b0daefb3b22b126cf99e34da6
read_at: 2026-12-11T16:53:51Z
license: MIT
license_file: licenses/mattpocock__skills.txt
engagement_count: 344876
engagement_metric: GitHub stars on mattpocock/skills
engagement_url: https://github.com/mattpocock/skills
engagement_date: 2026-12-11
---

Write a handoff document summarising the current conversation so a fresh agent can continue the work. Save to the temporary directory of the user's OS (`$TMPDIR`, else `/tmp`; `%TEMP%` on Windows) - not the current workspace.

Start the document with the date and time you wrote it, and tell the next agent that every claim was true then but may have moved on: check any state (branches, PRs, issues) before acting on it.

Include a "suggested skills" section in the document, naming which skills the next agent should call the Skill tool for.

Do not duplicate content already captured in other artifacts (specs, plans, ADRs, issues, commits, diffs). Reference them by path or URL instead.

Redact any sensitive information, such as API keys, passwords, or personally identifiable information.

If the user passed arguments, treat them as a description of what the next session will focus on and tailor the doc accordingly.

#!/usr/bin/env bash
# Seed discovery: runs the project-local last30days engine (keyless sources) over
# prompt/skill topics and writes one JSON report per topic to .l30/out/.
# last30days lives in .agents/skills/last30days (project-only install, gitignored);
# HOME is pointed at .l30/home so nothing is written to the user's global config.
set -euo pipefail
cd "$(dirname "$0")/../.."
S=.agents/skills/last30days/skills/last30days
mkdir -p .l30/home .l30/out
topics=(
  "Claude Code skills" "agent skills SKILL.md" "best prompts for coding agents"
  "system prompt" "prompt engineering" "Codex prompts" "CLAUDE.md AGENTS.md"
  "Claude Code subagents" "prompt library" "fabric patterns prompts"
  "code review prompt" "planning prompt for AI coding" "debugging with LLM prompt"
  "writing prompt ChatGPT" "research prompt deep research" "skills for Claude"
  "slash commands Claude Code" "cursor rules" "LLM prompt templates" "awesome prompts"
)
i=0
for t in "${topics[@]}"; do
  i=$((i+1))
  ( HOME=$PWD/.l30/home LAST30DAYS_MEMORY_DIR= timeout 600 python3 $S/scripts/last30days.py "$t" \
      --auto-resolve --search reddit,hackernews,github --emit=json --deep \
      > ".l30/out/topic-$i.json" 2> ".l30/out/topic-$i.err"; echo "$i $t done" ) &
done
wait

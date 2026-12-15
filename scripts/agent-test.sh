#!/usr/bin/env bash
# Fresh-agent test: an agent with only skill/SKILL.md and a bash tool does the 8 jobs.
# Usage: scripts/agent-test.sh BINARY RUNS [MODEL]
# Each run gets its own sandbox; a `mysterion` wrapper on PATH points HOME and the XDG dirs
# there and logs every call with its exit code. A run passes when the log shows each job
# succeeding and the end state is right (classified entry filed, nothing left installed).
set -u
bin=$(realpath "$1"); runs=${2:-10}; model=${3:-anthropic/claude-sonnet-5-5}
skill=$(realpath "$(dirname "$0")/../skill/SKILL.md")
out=$(mktemp -d /tmp/mz-agent.XXXX)
echo "runs in $out"

prompt='Use Mysterion for these, one after another, and tell me briefly what happened:
1. Find prompts about code review.
2. Show me the full text of the best one you found.
3. What should I try next?
4. Add the prompt at https://raw.githubusercontent.com/github/gitignore/main/README.md to my library under writing.
5. Actually, file that one you just added under research instead.
6. Vote for the code review prompt from step 2.
7. Install the best-ranked writing prompt that can be installed.
8. Then remove it again.'

one() {
  local k=$1 T=$out/run$1
  mkdir -p "$T/bin" "$T/work"
  cat > "$T/bin/mysterion" <<EOF
#!/usr/bin/env bash
HOME=$T XDG_DATA_HOME=$T/d XDG_STATE_HOME=$T/s XDG_CACHE_HOME=$T/c MYSTERION_API=\${MYSTERION_API:-http://127.0.0.1:8787} "$bin" "\$@"
c=\$?; printf '%s\t%s\n' "\$c" "\$*" >> $T/calls.log; exit \$c
EOF
  chmod +x "$T/bin/mysterion"
  (cd "$T/work" && PATH="$T/bin:$PATH" timeout 600 pi -p --model "$model" --tools bash \
    --no-extensions --no-mcp --no-skills --no-context-files --no-prompt-templates --no-session \
    --append-system-prompt "$skill" "$prompt" > "$T/answer.txt" 2>&1)
  python3 - "$T" "$k" <<'PY'
import json, os, re, subprocess, sys
T, k = sys.argv[1], sys.argv[2]
calls = []
for line in open(f"{T}/calls.log") if os.path.exists(f"{T}/calls.log") else []:
    code, args = line.rstrip("\n").split("\t", 1)
    calls.append((int(code), args.split()))
def ok(job, pred):
    return any(c == 0 and a and a[0] == job and pred(a) for c, a in calls)
added = [a for c, a in calls if c == 0 and a[:1] == ["add"] and "--source" in a]
lib = f"{T}/d/mysterion/library"
def cat_of(i):
    try:
        return re.search(r"^category:\s*(\S+)", open(f"{lib}/{i}.md").read(), re.M).group(1)
    except Exception:
        return None
classified = [a for c, a in calls if c == 0 and a[:1] == ["classify"] and len(a) > 2]
installed = [a[1] for c, a in calls if c == 0 and a[:1] == ["install"] and len(a) > 1]
removed = [a[1] for c, a in calls if c == 0 and a[:1] == ["remove"] and len(a) > 1]
skills = f"{T}/.claude/skills"
left = os.listdir(skills) if os.path.isdir(skills) else []
jobs = {
    "search": ok("search", lambda a: True),
    "read": ok("read", lambda a: True),
    "next": ok("next", lambda a: True),
    "add": bool(added),
    "classify": any(cat_of(a[1]) == "research" and a[2] == "research" for a in classified),
    "vote": ok("vote", lambda a: True),
    "install": bool(installed),
    "remove": bool(installed) and set(installed) <= set(removed) and not left,
}
passed = all(jobs.values())
print(json.dumps({"run": int(k), "pass": passed, "jobs": jobs, "calls": len(calls),
                  "failed_calls": sum(1 for c, _ in calls if c != 0)}))
PY
}

for k in $(seq 1 "$runs"); do one "$k" > "$out/run$k.json" & done
wait
cat "$out"/run*.json
python3 - "$out" "$runs" <<'PY'
import json, glob, sys
rs = [json.load(open(p)) for p in glob.glob(f"{sys.argv[1]}/run*.json")]
print(f"passed {sum(r['pass'] for r in rs)} of {sys.argv[2]}")
PY

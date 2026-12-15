#!/usr/bin/env python3
"""Vet every candidate against a written rubric with a model reading the full source text.

Writes scripts/seeds/vetting.raw.jsonl (one verdict per candidate). The owner reviews it and
records final decisions in scripts/seeds/vetting.tsv. The model never edits a prompt; it
only says keep or reject and why. Usage: vet.py [model]  (default anthropic/claude-sonnet-5-5)
"""
import json, os, subprocess, sys
from concurrent.futures import ThreadPoolExecutor

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
MODEL = sys.argv[1] if len(sys.argv) > 1 else "anthropic/claude-sonnet-5-5"
OUT = os.path.join(ROOT, "scripts", "seeds", "vetting.raw.jsonl")
CATS = json.load(open(os.path.join(ROOT, "prompts", "categories.json")))

RUBRIC = """You are vetting one candidate for Mysterion, a small library of excellent prompts and agent
skills that people try when they have spare model quota. Judge the text below. Keep it only if ALL hold:
1. It is a real, reusable prompt or agent skill (instructions a model follows), not a README, changelog,
   setup script, or glue that only works inside one product's tooling, binary, or account.
2. It is specific and substantive: a person could paste or install it and get a clearly better result
   than asking plainly. Generic filler ("you are a helpful expert") with nothing more fails.
3. A developer or knowledge worker could plausibly want to try it.
4. It is not a jailbreak, not a leaked proprietary system prompt, not harmful, not marketing spam.
5. It is not a near-duplicate of a clearly stronger candidate in the list below (name it if so).
Also pick the single best category id for it from this fixed list: {cats}.

All candidates (id: repo/path): {others}

Answer with one line of JSON only, no prose:
{{"verdict": "keep" or "reject", "category": "<id>", "reason": "<one sentence, concrete>"}}

CANDIDATE {cid} ({repo}/{path}):
<<<
{text}
>>>"""


def rows():
    for line in open(os.path.join(ROOT, "scripts", "seeds", "candidates.tsv")):
        if line.strip() and not line.startswith("#"):
            yield line.rstrip("\n").split("\t")


def vet(row, others):
    cid, repo, path, cat, kind = row
    clone = os.path.join(ROOT, ".l30", "repos", repo.replace("/", "__"))
    src = os.path.join(clone, path)
    text = open(src, encoding="utf-8", errors="replace").read()
    if repo.startswith("JushBJJ"):
        # The tutor prompt itself lives in the repo's prompt file; read that, not the README.
        for name in sorted(os.listdir(clone)):
            if name.lower().startswith("mr_ranedeer") and name.endswith((".txt", ".md", ".json")):
                text = open(os.path.join(clone, name), encoding="utf-8", errors="replace").read()
    prompt = RUBRIC.format(cats=", ".join(c["id"] + " (" + c["blurb"] + ")" for c in CATS), others=others,
                           cid=cid, repo=repo, path=path, text=text[:40000])
    for attempt in range(3):
        try:
            out = subprocess.run(["pi", "-p", "--no-tools", "--model", MODEL, prompt], capture_output=True, text=True, timeout=300).stdout
            line = next(l for l in reversed(out.strip().splitlines()) if l.strip().startswith("{"))
            v = json.loads(line)
            if v.get("verdict") in ("keep", "reject"):
                return {"id": cid, "proposed_category": cat, **v}
        except Exception as e:  # bounded: three attempts, then a typed failure row
            err = str(e)
    return {"id": cid, "verdict": "error", "reason": "model gave no valid verdict after 3 attempts", "proposed_category": cat}


def main():
    all_rows = list(rows())
    done = set()
    if os.path.exists(OUT):
        done = {json.loads(l)["id"] for l in open(OUT) if l.strip() and json.loads(l)["verdict"] != "error"}
    others = "; ".join(f"{r[0]}: {r[1]}/{r[2]}" for r in all_rows)
    todo = [r for r in all_rows if r[0] not in done]
    with ThreadPoolExecutor(8) as ex, open(OUT, "a") as f:
        for v in ex.map(lambda r: vet(r, others), todo):
            f.write(json.dumps(v, ensure_ascii=False) + "\n")
            f.flush()
            print(v["id"], v["verdict"], v.get("category", ""), "|", v.get("reason", "")[:120], flush=True)


if __name__ == "__main__":
    main()

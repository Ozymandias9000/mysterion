#!/usr/bin/env python3
"""Audit every seed in prompts/: live source link, dated engagement with its source, a licence
that matches the source repo, exactly one known category. A seed points at its file on the
repo's default branch; a copied seed keeps the text read there, with text_hash (sha256 of the
body) and read_at. The audit checks the hash matches the body and that the source still has the
same text; a source that has moved on since is reported as "changed upstream", not a failure,
because the public site re-reads sources and its update policy decides what goes live.

Network checks use raw.githubusercontent.com (no API quota). Prints one line per failure and a
summary; exit 0 only when every seed passes. Usage: audit.py [--offline]
"""
import datetime, hashlib, json, os, re, sys, urllib.request
from concurrent.futures import ThreadPoolExecutor

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
P = os.path.join(ROOT, "prompts")
CATS = {c["id"] for c in json.load(open(os.path.join(P, "categories.json")))}
OFFLINE = "--offline" in sys.argv
SRC = re.compile(r"^https://github\.com/([^/]+/[^/]+)/blob/HEAD/(.+)$")
CHANGED = []


def parse(path):
    text = open(path, encoding="utf-8").read()
    assert text.startswith("---\n"), "no front matter"
    end = text.index("\n---\n", 4)
    fm = {}
    for line in text[4:end].splitlines():
        k, _, v = line.partition(": ")
        if v.startswith('"'):
            v = json.loads(v)
        assert k not in fm, f"duplicate key {k}"
        fm[k] = v
    return fm, text[end + 5 :]


def strip_fm(src):
    if src.startswith("---\n"):
        end = src.find("\n---", 4)
        if end > 0:
            return src[end + 4 :].lstrip("\n")
    return src


def fetch(url):
    req = urllib.request.Request(url, headers={"User-Agent": "mysterion-audit"})
    with urllib.request.urlopen(req, timeout=30) as r:
        return r.read().decode("utf-8", errors="replace")


def audit(name):
    errs = []
    try:
        fm, body = parse(os.path.join(P, name))
    except Exception as e:
        return name, [f"unreadable: {e}"]
    need = ["title", "author", "summary", "kind", "category", "source", "license", "engagement_count",
            "engagement_metric", "engagement_url", "engagement_date"]
    errs += [f"missing {k}" for k in need if not fm.get(k)]
    if fm.get("category") not in CATS:
        errs.append(f"category {fm.get('category')!r} is not one of the {len(CATS)}")
    if not str(fm.get("engagement_count", "")).isdigit():
        errs.append("engagement_count is not a whole number")
    try:
        d = datetime.date.fromisoformat(fm.get("engagement_date", ""))
        if d > datetime.date.today():
            errs.append("engagement_date is in the future")
    except ValueError:
        errs.append("engagement_date is not YYYY-MM-DD")
    m = SRC.match(fm.get("source", ""))
    if not m:
        errs.append("source is not a GitHub file on the default branch (blob/HEAD)")
        return name, errs
    repo, rel = m.groups()
    sha = "HEAD"
    if fm.get("author") != repo.split("/")[0]:
        errs.append("author is not the owner of the source repo")
    if fm.get("engagement_url") != f"https://github.com/{repo}":
        errs.append("engagement_url is not the source repo")
    lic = fm.get("license")
    if lic == "link-only":
        if body.strip() or fm.get("text_hash"):
            errs.append("link-only seed carries a text")
    elif fm.get("text_hash") != "sha256:" + hashlib.sha256(body.strip("\n").encode()).hexdigest():
        errs.append("text_hash does not match the body")
    elif not re.match(r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$", fm.get("read_at", "")):
        errs.append("read_at is not an RFC 3339 UTC time")
    else:
        lf = fm.get("license_file")
        if lic != "CC0-1.0" and not (lf and os.path.isfile(os.path.join(P, lf))):
            errs.append("copied seed has no licence text in prompts/licenses")
    if OFFLINE:
        return name, errs
    raw = f"https://raw.githubusercontent.com/{repo}/{sha}/{rel}"
    try:
        src = fetch(raw).replace("\r\n", "\n")  # line endings are normalised to LF on copy
    except Exception as e:
        return name, errs + [f"source not reachable: {e}"]
    if lic != "link-only" and strip_fm(src).strip("\n") != body.strip("\n"):
        CHANGED.append(name)
    if lic != "link-only":
        # The licence text we ship must be the one in the repo (repo root or the skill folder).
        ours = open(os.path.join(P, fm["license_file"]), encoding="utf-8").read().strip()
        dirs = ["", os.path.dirname(rel) + "/"] if os.path.dirname(rel) else [""]
        found = False
        for d in dirs:
            for f in ("LICENSE", "LICENSE.txt", "LICENSE.md"):
                try:
                    if fetch(f"https://raw.githubusercontent.com/{repo}/{sha}/{d}{f}").strip() == ours:
                        found = True
                        break
                except Exception:
                    pass
            if found:
                break
        if not found:
            errs.append("shipped licence text does not match a LICENSE file in the source")
    return name, errs


def main():
    names = sorted(n for n in os.listdir(P) if n.endswith(".md"))
    with ThreadPoolExecutor(16) as ex:
        results = list(ex.map(audit, names))
    bad = [(n, e) for n, e in results if e]
    for n, errs in bad:
        for e in errs:
            print(f"FAIL {n}: {e}")
    cats = {}
    for n in names:
        try:
            cats.setdefault(parse(os.path.join(P, n))[0].get("category"), 0)
            cats[parse(os.path.join(P, n))[0].get("category")] += 1
        except Exception:
            pass
    copied = sum(1 for n in names if parse(os.path.join(P, n))[0].get("license") != "link-only")
    print(json.dumps({"seeds": len(names), "passed": len(names) - len(bad), "failed": len(bad),
                      "copied": copied, "link_only": len(names) - copied, "categories": cats,
                      "network": not OFFLINE, "changed_upstream": sorted(CHANGED),
                      "needs_files": sum(1 for n in names if parse(os.path.join(P, n))[0].get("needs_files") == "true")}, sort_keys=True))
    sys.exit(1 if bad else 0)


if __name__ == "__main__":
    main()

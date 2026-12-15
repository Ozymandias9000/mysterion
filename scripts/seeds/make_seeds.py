#!/usr/bin/env python3
"""Turn vetted candidates into prompts/<id>.md, copying each source verbatim.

Inputs:
  scripts/seeds/candidates.tsv       id, repo, path, category, kind
  scripts/seeds/vetting.tsv          id, verdict (keep|reject), reason  (only keeps are written)
  scripts/seeds/evidence/engagement-*.json   last30days --github-repo output (stars, dated)
  .l30/repos/<owner>__<repo>          shallow clones (git clone --depth 1)

Each seed points at its source on the repo's default branch (blob/HEAD) and keeps the text
read there now, with its sha256 and the time read; the public site re-reads it later. Nothing
is rewritten: the body is the source file minus its own front matter. Title and summary come
from the source's name/description (or first heading/sentence for Fabric). A source with no
licence keeps no text (link-only). A skill whose SKILL.md uses sibling files keeps its text
but is marked needs_files (install refuses it). Usage: make_seeds.py [--candidates-only]
"""
import concurrent.futures, datetime, glob, hashlib, json, os, re, subprocess, sys, urllib.request

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
REPOS = os.path.join(ROOT, ".l30", "repos")
OUT = os.path.join(ROOT, "prompts")
LIC = os.path.join(OUT, "licenses")


def load_tsv(name):
    rows = []
    path = os.path.join(ROOT, "scripts", "seeds", name)
    if not os.path.exists(path):
        return rows
    for line in open(path, encoding="utf-8"):
        if line.startswith("#") or not line.strip():
            continue
        rows.append(line.rstrip("\n").split("\t"))
    return rows


def engagement():
    stars = {}
    for f in sorted(glob.glob(os.path.join(ROOT, "scripts", "seeds", "evidence", "engagement-*.json"))):
        d = json.load(open(f))
        date = d["generated_at"][:10]
        for r in d["results"]:
            if r["source"] == "github" and "stars" in r["engagement"]:
                repo = r["url"].removeprefix("https://github.com/")
                stars[repo.lower()] = (r["engagement"]["stars"], r["url"], date)
    return stars


def split_front_matter(text):
    if text.startswith("---\n"):
        end = text.find("\n---", 4)
        if end > 0:
            import yaml

            try:
                fm = yaml.safe_load(text[4:end]) or {}
            except Exception:
                fm = {}
            body = text[end + 4 :].lstrip("\n")
            return (fm if isinstance(fm, dict) else {}), body
    return {}, text


def one_line(s):
    return re.sub(r"\s+", " ", str(s)).strip()


def cut(s, n=280):
    s = one_line(s)
    if len(s) <= n:
        return s
    m = re.match(r"(.{40,%d}?[.!?])\s" % n, s)
    return m.group(1) if m else s[: n - 1].rstrip() + "…"


def repo_license(clone, skill_dir):
    """(spdx, license file path) or (None, None)."""
    for d in (skill_dir, clone):
        for name in ("LICENSE", "LICENSE.txt", "LICENSE.md", "LICENSE.md"):
            p = os.path.join(d, name)
            if os.path.isfile(p):
                head = open(p, encoding="utf-8", errors="replace").read(400)
                if "MIT License" in head or "Permission is hereby granted, free of charge" in open(p, errors="replace").read():
                    return "MIT", p
                if "Apache License" in head:
                    return "Apache-2.0", p
                if "CC0" in head or "Creative Commons Zero" in head:
                    return "CC0-1.0", p
                return None, None
        if d == clone:
            break
    return None, None


def self_contained(path, body):
    """A skill is copyable alone when its text does not lean on sibling files."""
    d = os.path.dirname(path)
    if os.path.basename(path) != "SKILL.md":
        return True
    siblings = []
    for root, dirs, files in os.walk(d):
        dirs[:] = [x for x in dirs if not x.startswith(".")]
        for f in files:
            rel = os.path.relpath(os.path.join(root, f), d)
            if rel in ("SKILL.md",) or rel.startswith("agents/") or rel.upper().startswith("LICENSE"):
                continue
            siblings.append(rel)
    for rel in siblings:
        top = rel.split(os.sep)[0]
        if rel in body or (os.sep in rel and (top + "/") in body) or os.path.basename(rel) in body:
            return False
    return True


def quote(v):
    v = str(v)
    plain = v and v == v.strip() and ": " not in v and " #" not in v and not v.endswith(":") and not re.search(r'["\n\t\\]', v) and v[0] not in "'#:{}[]&*!|>%@`-?,"
    return v if plain else json.dumps(v, ensure_ascii=False)


def humanize(name):
    s = name.replace("_", " ").replace("-", " ").strip()
    return s[:1].upper() + s[1:]


def fetch(repo, rel):
    """The source as it is now on the default branch, with LF line endings."""
    url = f"https://raw.githubusercontent.com/{repo}/HEAD/{rel}"
    req = urllib.request.Request(url, headers={"User-Agent": "mysterion-seeds"})
    with urllib.request.urlopen(req, timeout=20) as r:
        data = r.read(256 * 1024 + 1)
    if len(data) > 256 * 1024:
        raise ValueError(f"{url} is larger than 256 KB")
    return data.decode("utf-8").replace("\r\n", "\n").replace("\r", "\n")


def text_hash(body):
    return "sha256:" + hashlib.sha256(body.strip("\n").encode()).hexdigest()


def main():
    stars = engagement()
    vet = {r[0]: (r[1], r[2]) for r in load_tsv("vetting.tsv")}
    os.makedirs(LIC, exist_ok=True)
    report = []
    rows = load_tsv("candidates.tsv")
    keep = [r for r in rows if vet.get(r[0], ("unvetted",))[0] == "keep"]
    live = {}
    if "--candidates-only" not in sys.argv:
        with concurrent.futures.ThreadPoolExecutor(8) as ex:
            futs = {r[0]: ex.submit(fetch, r[1], r[2]) for r in keep}
            for cid, f in futs.items():
                live[cid] = f.result()
    read_at = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    for row in rows:
        cid, repo, rel, cat, kind = row
        clone = os.path.join(REPOS, repo.replace("/", "__"))
        path = os.path.join(clone, rel)
        if not os.path.isfile(path):
            report.append((cid, "missing", rel))
            continue
        text = live.get(cid) or open(path, encoding="utf-8").read()
        fm, body = split_front_matter(text)
        spdx, lic_path = repo_license(clone, os.path.dirname(path))
        if repo == "JushBJJ/Mr.-Ranedeer-AI-Tutor":
            body = ""
        copyable = spdx is not None and body.strip() != ""
        needs_files = not self_contained(path, body)
        name = fm.get("name") or os.path.basename(os.path.dirname(path)) if rel.endswith("SKILL.md") else os.path.basename(os.path.dirname(path))
        if repo.startswith("JushBJJ"):
            name = "Mr. Ranedeer AI Tutor"
        title = humanize(name)
        desc = fm.get("description")
        if not desc:
            # Fabric: first sentence after the IDENTITY heading; else first paragraph.
            m = re.search(r"#\s*IDENTITY[^\n]*\n+(.+?)(?:\n\n|$)", text, re.S)
            desc = (m.group(1) if m else next((p for p in text.split("\n\n") if p.strip() and not p.startswith("#")), title))
            if repo.startswith("JushBJJ"):
                # Verbatim first sentence of the repo README.
                desc = next(l for l in open(os.path.join(clone, "README.md"), encoding="utf-8") if l.startswith("Unlock"))
        summary = cut(desc)
        stars_n, stars_url, date = stars[repo.lower()]
        report.append((cid, ("copy+needs-files" if needs_files else "copy") if copyable else "link-only", spdx or "none"))
        if "--candidates-only" in sys.argv:
            continue
        verdict, cat = vet.get(cid, ("unvetted", cat))
        if verdict != "keep":
            continue
        lic_rel = ""
        if copyable and spdx != "CC0-1.0":
            # A licence in the skill's own folder can differ from the repo's: name it by folder.
            here = os.path.dirname(lic_path)
            suffix = "" if os.path.samefile(here, clone) else "__" + os.path.basename(here)
            lic_rel = "licenses/" + repo.replace("/", "__") + suffix + ".txt"
            open(os.path.join(OUT, lic_rel), "w", encoding="utf-8").write(open(lic_path, encoding="utf-8").read())
        fields = [
            ("title", title),
            ("author", repo.split("/")[0]),
            ("summary", summary),
            ("kind", kind),
            ("category", cat),
            ("source", f"https://github.com/{repo}/blob/HEAD/{rel}"),
            ("text_hash", text_hash(body) if copyable else ""),
            ("read_at", read_at if copyable else ""),
            ("needs_files", "true" if copyable and needs_files else ""),
            ("license", spdx if copyable else "link-only"),
            ("license_file", lic_rel),
            ("engagement_count", stars_n),
            ("engagement_metric", "GitHub stars on " + repo),
            ("engagement_url", stars_url),
            ("engagement_date", date),
        ]
        out = "---\n" + "".join(f"{k}: {quote(v)}\n" for k, v in fields if v != "") + "---\n"
        if copyable:
            out += "\n" + body.rstrip("\n") + "\n"
        open(os.path.join(OUT, cid + ".md"), "w", encoding="utf-8").write(out)
    for r in report:
        print("\t".join(map(str, r)))


if __name__ == "__main__":
    main()

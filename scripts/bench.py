#!/usr/bin/env python3
"""p95 wall time per offline command at 10,000 entries.

Usage: scripts/bench.py BINARY [N_ENTRIES] [RUNS]

Builds an isolated home whose library holds N_ENTRIES files (the 100 seeds plus numbered
copies of them), points MYSTERION_API at a closed port so nothing reaches the network, then
runs each command RUNS times and prints min, p50 and p95 in milliseconds. Each timing is the
whole process: start, load the library, answer, exit.
"""
import json, os, re, resource, shutil, subprocess, sys, tempfile, time


def cpu_ms():
    r = resource.getrusage(resource.RUSAGE_CHILDREN)
    return (r.ru_utime + r.ru_stime) * 1000

binary = os.path.abspath(sys.argv[1])
n_entries = int(sys.argv[2]) if len(sys.argv) > 2 else 10_000
runs = int(sys.argv[3]) if len(sys.argv) > 3 else 40

home = tempfile.mkdtemp(prefix="mz-bench.")
env = {"PATH": os.environ["PATH"], "HOME": home, "XDG_DATA_HOME": f"{home}/data",
       "XDG_STATE_HOME": f"{home}/state", "MYSTERION_API": "http://127.0.0.1:1"}


def run(*args, check=True):
    p = subprocess.run([binary, *args], env=env, capture_output=True, text=True)
    if check and p.returncode != 0:
        sys.exit(f"{' '.join(args)}: exit {p.returncode}: {p.stderr.strip()}")
    return p


# The first run seeds the library; then fill it with copies up to n_entries.
run("search", "x", "--json")  # opening the library seeds it
lib = f"{home}/data/mysterion/library"
seeds = sorted(f for f in os.listdir(lib) if f.endswith(".md"))
for i in range(n_entries - len(seeds)):
    src = seeds[i % len(seeds)]
    shutil.copyfile(f"{lib}/{src}", f"{lib}/{src[:-3]}-copy{i:05d}.md")
count = sum(1 for f in os.listdir(lib) if f.endswith(".md"))
env["XDG_CACHE_HOME"] = f"{home}/cache"
t = time.perf_counter()
run("search", "x", "--json")
first = (time.perf_counter() - t) * 1000  # builds the index

ids = [f[:-3] for f in sorted(os.listdir(lib)) if f.endswith(".md")]
copyable = next(x for x in ids if x.startswith("matt-grilling-copy"))
local_dir = f"{home}/.claude/skills/hand-made"
os.makedirs(local_dir)
with open(f"{local_dir}/SKILL.md", "w") as f:
    f.write("---\nname: hand-made\ndescription: A skill made by hand.\n---\n\nDo it.\n")

paste = f"{home}/paste.md"
with open(paste, "w") as f:
    f.write("Benchmark pasted prompt.\n")
jobs = {
    "search": lambda k: ("search", "review code", "--json"),
    "read": lambda k: ("read", ids[(k * 97) % len(ids)], "--json"),
    "next": lambda k: ("next", "--json"),
    "list --mine": lambda k: ("list", "--mine", "--json"),
    "classify": lambda k: ("classify", copyable, ["coding", "review"][k % 2], "--json"),
    "add": lambda k: ("add", "--title", f"Bench {k}", "--summary", "s", "--category", "coding",
                      "--author", "bench", "--file", paste, "--json"),
    "install": lambda k: ("install", copyable, "--json"),
}

results, cpus = {}, {}
for name, make in jobs.items():
    times, cpu = [], []
    for k in range(runs):
        args = make(k)
        c, t = cpu_ms(), time.perf_counter()
        p = run(*args, check=False)
        times.append((time.perf_counter() - t) * 1000)
        cpu.append(cpu_ms() - c)
        if p.returncode != 0:
            sys.exit(f"{name}: exit {p.returncode}: {p.stderr.strip()}")
        if name == "install":  # undo outside the clock, so the next install starts clean
            run("remove", copyable)
    results[name], cpus[name] = sorted(times), sorted(cpu)

# remove needs an install before each run; time it separately, the install outside the clock.
times, cpu = [], []
for k in range(runs):
    run("install", copyable)
    c, t = cpu_ms(), time.perf_counter()
    p = run("remove", copyable, "--json", check=False)
    times.append((time.perf_counter() - t) * 1000)
    cpu.append(cpu_ms() - c)
    if p.returncode != 0:
        sys.exit(f"remove: exit {p.returncode}: {p.stderr.strip()}")
results["remove"], cpus["remove"] = sorted(times), sorted(cpu)


def pct(xs, q):
    return xs[min(len(xs) - 1, int(round(q * (len(xs) - 1))))]


print(f"entries {count}, runs {runs} per command, cpus {len(os.sched_getaffinity(0))}, load {os.getloadavg()[0]:.1f}, offline")
print(f"first run after the files changed (builds the index): {first:.0f} ms")
print(f"{'command':<14}{'min':>8}{'p50':>8}{'p95':>8}  wall ms; cpu ms p50 p95 (user+sys, all threads)")
worst = 0
for name, xs in results.items():
    worst = max(worst, pct(xs, .95))
    cs = cpus[name]
    print(f"{name:<14}{xs[0]:8.1f}{pct(xs, .5):8.1f}{pct(xs, .95):8.1f}   {pct(cs, .5):6.1f}{pct(cs, .95):6.1f}")
print(f"worst p95 {worst:.1f} ms: {'PASS' if worst < 50 else 'FAIL'} (target under 50 ms)")
shutil.rmtree(home)

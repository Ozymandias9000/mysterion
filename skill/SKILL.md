---
name: mysterion
description: On-demand skill & prompt loader (`mys`). Search with `mys s <topic> --compact`, load with `mys use <id>` (tracks usage & returns companion folder paths), or check `mys stats`.
---

# Mysterion (`mys`)

`mys` keeps specialized skills out of the system prompt and tracks what actually gets used.

## Workflow

1. When `mys route` hints at a skill, load it with `mys use <id> --via router`.
2. Otherwise search on demand (fuzzy-tolerant): `mys s <topic> --compact --limit 5`.
3. Load and record the pull (prints raw body plus `<!-- skill-dir: ... -->` when the skill has scripts or assets): `mys use <id>` (alias `mys u <id>`).

## Other commands

- `mys r <id>` (`--raw` or `--json`): peek without logging a use.
- `mys stats [--since 7d] [--prune] [--json]`: usage counts (router vs manual) and unused skills.
- `mys route "<prompt>" [--json]`: test which offloaded skills match a prompt.
- `mys n [--raw]`: next untried library entry (exit 7 when none left).
- `mys ls --mine`, `mys sync`, `mys v <id>`, `mys cats`.

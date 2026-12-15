# Mysterion

**Keep your coding agent's skills out of its system prompt. Load them only when a task needs one.**

`mys` is a small CLI and terminal UI for your library of prompts and agent skills (Claude Code, Codex, Pi, and anything else that reads `SKILL.md` files). Your agent keeps one tiny always-on skill. Everything else waits in your library until `mys use` loads it, and `mys stats` shows which skills actually get used, so you can prune the rest.

![The Mysterion terminal UI: your library on the left, the selected skill on the right](docs/tui.png)

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/Ozymandias9000/mysterion/main/install.sh | sh
```

This installs `mysterion` and its short name `mys` into `~/.local/bin` on Linux or macOS (Intel or Apple Silicon) and checks the download's checksum. Set `MYS_INSTALL_DIR` to put them somewhere else, or `MYS_VERSION` to pin a release. [mise](https://mise.jdx.dev) users can run `mise use -g github:Ozymandias9000/mysterion` instead.

## Use it

```sh
mys                          # browse your library and the public one
mys s review --compact       # search your saved skills
mys use code-review          # load a skill and record the use
mys s --public brainstorming # search the public library
mys save <id>                # save a public skill into your library
mys stats --prune --days 30  # see what never gets used
```

Your library lives in `~/.local/share/mysterion/skills/<name>/SKILL.md`, and skills already in `~/.claude/skills` show up too. The public library is community-ranked; browse it at [mysterion.nick-p-murphy-c3d.workers.dev](https://mysterion.nick-p-murphy-c3d.workers.dev).

## Use it from your agent

1. Copy [`skill/SKILL.md`](skill/SKILL.md) into your agent's skills folder, for example `~/.claude/skills/mysterion/SKILL.md`. It teaches the agent to search with `mys s` and load with `mys use`.
2. Move the skills you don't need in every session into `~/.local/share/mysterion/skills`.
3. Optional: run `mys route --hook` from a `UserPromptSubmit` hook. It matches each prompt against your skills in under 15 ms and suggests the right one to load.

## Commands

Run `mys --help` for every flag. Each command takes `--json`.

| Command | What it does |
| --- | --- |
| `mys` | Terminal UI for your library and the public one |
| `mys s <words>` | Fuzzy search your skills (`--public`, `--all`, `--compact`, `--limit N`) |
| `mys use <id...>` | Load skills, print their companion folders, record the use |
| `mys r <id>` | Read a skill without recording a use |
| `mys save <id>` / `mys unsave <id>` | Add a public skill to your library, or remove one |
| `mys stats` | Usage by source (`--since 7d`, `--prune --days 30`) |
| `mys route "<prompt>"` | Test which skills a prompt would match |
| `mys web` | Your library and the public one in the browser at `127.0.0.1:7979` |
| `mys add`, `mys submit`, `mys vote` | Add entries, submit a skill for the public library, vote |

<details>
<summary>Environment variables</summary>

| Variable | Default | Purpose |
| --- | --- | --- |
| `MYSTERION_SKILLS` | `~/.local/share/mysterion/skills` | Your library |
| `MYSTERION_LIBRARY` | `~/.local/share/mysterion/library` | Cached copy of the public library |
| `MYSTERION_API` | the public site | Public library server |
| `MYSTERION_ROUTE_RULES` | `<skills>/.route-rules.json` | Extra match rules for `mys route` |

</details>

<details>
<summary>Build from source</summary>

Needs Go 1.26 or newer.

```sh
git clone https://github.com/Ozymandias9000/mysterion.git && cd mysterion
./scripts/build.sh ~/.local/bin/mysterion && ln -sf mysterion ~/.local/bin/mys
```

The repository holds the Go CLI and TUI (`cmd/`, `internal/`), the Cloudflare Worker behind the public library (`worker/`, see [docs/PUBLISH.md](docs/PUBLISH.md) to run your own), seed entries (`prompts/`) and the agent skill (`skill/`). A `v*` tag publishes release binaries.

</details>

# Mysterion design note

Written before the first line of code, per the writer design obligation. It states the
domain model, its states, and where each fact lives.

## Domain

**Entry**: one prompt or skill, one markdown file `prompts/<id>.md` (front matter + body).
The file is the only source of truth for an entry. `id` is the file name, never repeated inside.

| Field | Meaning |
|---|---|
| `title`, `summary` | what it is, one line each |
| `kind` | `prompt` or `skill` (closed) |
| `category` | exactly one of the 12 fixed categories (closed, `internal/library/category.go`) |
| origin | see union below |

**Origin** is a closed union decoded once from front matter:

- `Seed` (has `engagement`): needs `source` (URL), `engagement {count, metric, url, date}` and
  a `license`. The license splits again:
  - `Copied{SPDX}`: the licence allows copying, body is the verbatim text.
  - `LinkOnly`: `license: link-only`, the body must be empty; readers follow `source`.
- `Contributed` (no `engagement`): added by a user or approved from the public queue; body
  required, `source` optional.

A file that fits none of these is a typed decode refusal (exit 1 on load is never silent: the
bad file is named). A link-only body or a seed without engagement cannot be represented.

**Text** is a second closed union: how the body relates to its source.

- `Pasted`: no link; the body is the text.
- `Followed{hash, read_at, changed_at, failed_at}`: the entry points at its source URL and the
  body is the last text read from it. `changed_at` is set only when a re-read found different
  text; `failed_at` means the last read failed and the older copy is kept and said so.
- `Withheld`: link-only seeds; nothing is copied.

Sources are https only, size-capped and untrusted: markdown is rendered with raw HTML escaped
and only http(s) links (`rel="noopener"`).

**Category** list (fixed, at most 12): coding, debugging, review, testing, planning, agents,
writing, research, design, data, learning, thinking.

## User state (local, per machine)

`$XDG_STATE_HOME/mysterion/state.json`: `tried` (id → time), `installed` (id → path, the
installed text's hash, and whether mysterion created the parent folder), `voted` (id → time), `counts` (last fetched public
tallies with fetch time). `tried` is set when `next` shows an entry, when it is installed, or
voted. Counts are a cache of the Worker's tallies; the Worker is their source of truth.

**Install** writes `<dir>/<id>/SKILL.md` (default dir `~/.claude/skills`) carrying a
`mysterion-id` marker. **Remove** deletes only a folder whose marker matches, then the
parent folder too if mysterion created it and it is now empty, then the record: no trace.
Link-only entries cannot be installed (typed refusal, exit 6). An installed copy never changes
by itself: when the library's text hash differs from the installed hash the CLI reports
`update_available` and installing again takes the new text, on the user's word.

**My library** is what is on this machine: installed entries, plus skills found in the skill
folders that carry no `mysterion-id` marker ("only on this machine"). Those are read and can
be submitted (`mysterion submit <name>`), never voted on or removed by Mysterion.

**Ranking** (`next`, default `search` order): public votes desc, then seed engagement count
desc, then id. Engagement counts are never mixed into votes.

## Votes (Worker + D1)

`votes(prompt_id, voter)` primary key: a second insert is ignored, so a repeat vote cannot raise
the count. `tallies(prompt_id, count)` is a derived count kept by an `AFTER INSERT` trigger in the
same transaction; it exists only so page views read one row per prompt instead of every vote
(D1 free plan bills rows read). Voter identity is a closed union:

- `Browser`: passed Turnstile; voter = SHA-256 of a random id held in the browser's localStorage.
- `Address`: no Turnstile token (CLI, scripts); voter = HMAC(salt, IP). One vote per address
  per prompt, so skipping the bot check buys nothing a bot could not get from one IP anyway.

Every write is rate-limited per IP (Workers Rate Limiting binding). Unknown or deleted prompt ids
are refused (checked against listed rows in `entries`).

## Catalog and admin (Worker + D1)

`entries(id, head, body, html, sha, deleted_at)` holds the live skill list in D1 (migration
`0003_entries.sql`). `head + body` is the exact markdown file the CLI reads; `html` (rendered
markdown) and `sha` (file sha256) are caches updated only by `putEntry` on write. `licenses(path,
text)` holds the copied licence texts. `prompts/` is the first load (`worker/scripts/load.mjs`)
and the offline fallback shipped in the CLI binary.

`catalog(one, version)` holds a single counter incremented by triggers on `entries` and
`licenses`. Each Worker isolate caches the listed catalog keyed by `version`, so any admin change
shows on the next page view everywhere while ordinary views read only this one row.

Deleted entries stay in `entries` with `deleted_at` set (hidden from public pages, votes, and
`/api/library`). They are recoverable via Undo or the Bin filter for 30 days (`BIN_DAYS` in
`worker/src/follow.ts`), after which the 30-minute cron purges them.

The admin page lives at `/admin/` behind Cloudflare Access. Because the Worker serves static
assets, Cloudflare's asset router does not pass `ctx.access` to the user Worker, so
`worker/src/access.ts` verifies the `Cf-Access-Jwt-Assertion` RS256 token directly against
`ACCESS_TEAM/cdn-cgi/access/certs` and checks `iss`, `aud` (`ACCESS_AUD`), `exp`, `nbf`, and
`ADMIN_EMAILS`. Any missing setting or header fails closed with 403.

`mysterion sync` reads `/api/library` (sha256 map of listed files) and fetches only new or
changed files from `/api/library/files` in batches of 50. Untouched entries removed by the admin
are withdrawn from the local library (and dropped from `.seeds` so an admin undo restores them);
entries the person changed locally are kept.

## Following sources (Worker + D1)

`texts(prompt_id, …)` keeps only what the re-read needs between runs (`checked_at`, `error`,
`held_*`, `dismissed_hash`). The live copy lives in `entries` itself. A cron re-reads the 20
least recently checked sources every 30 minutes, server-side, and purges bin rows older than 30
days. What happens to a changed text is one function, `onSourceChange` in `worker/src/texts.ts`:
The owner chose adopt-at-once, so the new text goes live and votes stay. The hold path
(`held_*`, approved with `mysterion pending`) is kept, so hold-for-approval is a one-line change.
If a read fails the last good copy stays and the page says so.

## Submissions

Strangers submit on `/submit` (Turnstile + rate limit); `mysterion submit` sends without a
token and is rate-limited per IP. A submission is a row in `pending` and is never rendered
publicly. The owner approves or rejects from `/admin/` (Review tab) or via the CLI
(`mysterion pending`, bearer `MYSTERION_OWNER_TOKEN`): approving inserts the entry into `entries`
and deletes the `pending` row in one step; rejecting deletes the row.

## Faces

- CLI: `--json` everywhere, never prompts without a TTY, exit codes 0 ok, 1 internal, 2 usage,
  3 not found, 4 conflict, 5 network, 6 refused, 7 nothing left.
- TUI: same binary, `mysterion` with no args on a TTY. Styling lives only in `internal/tui/theme.go`.
- Web: Worker-rendered HTML from D1 (`worker/src/site.ts`), with CSS, JS, and fonts served as
  Workers static assets. Styling lives only in `worker/static/theme.css`; markup lives in
  `worker/static/render.js`, shared by the Worker and the local page. `/admin/` is a separate
  Access-protected page (`worker/static/admin/`).
- Local page: `mysterion web` serves the same page from the binary (assets embedded) on
  127.0.0.1 only. It refuses other Host headers and any change without the random token of
  that run. It adds the My library / Public library switch; Install and Remove act there.
  The TUI has the same switch on tab and opens where it was left.

## Functional core

Decoding, validation, ranking, search, vote-identity choice and remove-safety are pure
functions returning typed outcomes; files, network and D1 are at the edges.

## Speed (the index)

The markdown files stay the truth. A cache in `os.UserCacheDir()/mysterion/` makes offline
commands fast at 10,000 entries; deleting it only costs one slow command (about 2 s) that
rebuilds it.

- `index-<hash>.gob`: every entry's list fields in a flat binary file, mapped into memory.
  It is trusted while the library folder's size and time match; `Get` compares each file it
  reads, so a file edited in place by hand drops the index.
- `.log`: each file Mysterion writes appends one record instead of rewriting the full file;
  a load past 256 records folds them back in.
- `.words`: each entry's distinct lower-cased words. `.vocab`: every distinct word once with
  the entries it occurs in, so search scans the words instead of the entries; entries written
  since (in the log) are searched through their own words.
- Lists are built lazily: ranking and search work on the index records and build full entries
  only for what they print.
- Glamour is vendored without chroma (`third_party/`): its start-up cost about 18 ms and the
  theme draws code in plain ink anyway. Short CLI commands run with the garbage collector off.
- `scripts/bench.py BIN 10000 40` measures p95 per command. Unix systems map the files;
  others (Windows) read them whole.

## Free plan capacity

Limits from Cloudflare's docs, read 2026-12-11:
[Workers limits](https://developers.cloudflare.com/workers/platform/limits/),
[Workers pricing](https://developers.cloudflare.com/workers/platform/pricing/),
[D1 pricing](https://developers.cloudflare.com/d1/platform/pricing/),
[Turnstile plans](https://developers.cloudflare.com/turnstile/plans/),
[Cache API](https://developers.cloudflare.com/workers/runtime-apis/cache/).

| Limit (Workers Free) | Value |
| --- | --- |
| Worker requests | 100,000 a day |
| CPU per request | 10 ms |
| Static asset requests | free and unlimited |
| D1 rows read | 5 million a day (resets 00:00 UTC) |
| D1 rows written | 100,000 a day |
| Turnstile challenges | unlimited, up to 20 widgets |

What each action costs here (counted from the code and schema, not measured on Cloudflare):

- A list page view (`/`) is one Worker request; CSS, JS and fonts are static assets. On a warm
  isolate it reads 1 row (`catalog.version`) plus the vote counts (`tallies`, cached 30 s per
  Cloudflare location, else 1 row per voted entry, at most ~100 with the seeds). On a cold
  isolate or right after a catalog edit, `catalog()` reads all listed `entries` + `licenses`
  (~115 rows for 100 entries) once and caches them per `catalog.version`.
- A detail page view (`/p/<id>/`) is one Worker request: 1 row for `catalog.version` (warm),
  1 row by primary key from `entries` (pre-rendered `html` included), plus cached `tallies`.
- `mysterion sync` when up to date is 2 Worker requests (`/api/votes` and `/api/library`):
  1 row for `catalog.version` (warm) plus cached `tallies`. Fetching changed files reads 1 row
  per changed file by primary key.
- A new vote is one Worker request, 1 row read (`entries` by primary key), and 2 rows written
  (the vote and its tally, by trigger). A repeat vote writes nothing.
- An admin bulk action writes 1 row per affected entry plus 1 `catalog` version bump per
  statement.
- The cron re-reads 20 links every 30 minutes (48 runs a day): reads listed entries + `texts`
  once per run, writes a row only on change or bin purge.

So, per day on the free plan:

- Page views, syncs, and votes share 100,000 Worker requests.
- New votes stop at 50,000 (rows written).
- Page views: up to about 99,900 when the isolate and 30 s tally cache are warm (1–2 rows read
  each). Without the tally cache and with 100 voted entries, rows read stop them at about
  49,000 (5,000,000 / 102). Even with 500 entries, warm page views stay limited by the 100,000
  Worker request cap rather than D1 rows read.

Not measured: CPU per request on Cloudflare (local `wrangler dev` does not report it).

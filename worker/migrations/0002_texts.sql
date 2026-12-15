-- What the scheduled re-read (index.ts scheduled) learned about each followed entry's source.
-- live_* NULL means the copy built into the static page is still the live text; a row then only
-- records when the source was last checked and whether that failed. held_* is a newer text the
-- update policy (texts.ts onSourceChange) kept back for the owner; dismissed_hash is one the
-- owner turned down, so it is not held again.
CREATE TABLE texts (
  prompt_id      TEXT PRIMARY KEY,
  checked_at     TEXT NOT NULL,  -- last attempt, successful or not (RFC 3339)
  failed_at      TEXT,           -- set while the latest read failed; the live copy stays
  error          TEXT,
  live_hash      TEXT,
  live_body      TEXT,
  live_html      TEXT,           -- rendered once when adopted, so a page view does no markdown work
  live_read_at   TEXT,
  held_hash      TEXT,
  held_body      TEXT,
  held_read_at   TEXT,
  dismissed_hash TEXT
) WITHOUT ROWID;

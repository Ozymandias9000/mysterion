-- One row per (prompt, voter). The primary key is what makes a repeat vote a no-op.
-- voter is "b:<sha256 of the browser's random id>" (passed Turnstile) or
-- "a:<hmac of the IP address>" (no Turnstile token, e.g. the CLI).
CREATE TABLE votes (
  prompt_id  TEXT NOT NULL,
  voter      TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (prompt_id, voter)
) WITHOUT ROWID;

-- Derived count, kept by the trigger in the same transaction as the insert. It exists so
-- a page view reads one row per prompt instead of every vote (D1 bills rows read).
CREATE TABLE tallies (
  prompt_id TEXT PRIMARY KEY,
  count     INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TRIGGER votes_tally AFTER INSERT ON votes BEGIN
  INSERT INTO tallies (prompt_id, count) VALUES (NEW.prompt_id, 1)
  ON CONFLICT (prompt_id) DO UPDATE SET count = count + 1;
END;

-- Strangers' submissions. A row here is pending by definition: approving writes the prompt
-- into git and deletes the row; rejecting deletes the row. Never rendered publicly.
CREATE TABLE pending (
  id         TEXT PRIMARY KEY,
  title      TEXT NOT NULL,
  author     TEXT NOT NULL,
  summary    TEXT NOT NULL,
  kind       TEXT NOT NULL CHECK (kind IN ('prompt', 'skill')),
  category   TEXT NOT NULL,
  source     TEXT NOT NULL DEFAULT '',
  body       TEXT NOT NULL,
  created_at INTEGER NOT NULL
) WITHOUT ROWID;

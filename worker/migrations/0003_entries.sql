-- The skill list moves from files baked into each deploy into the database, so the owner can
-- import, delete and recategorise without a deploy. prompts/ is the first load
-- (scripts/load.mjs) and the offline copy the CLI ships.

-- One row per entry. head + body ARE the entry's file, byte for byte (front matter lines, then the
-- text), in the format internal/library/entry.go reads: the only source of truth for an entry.
-- html and sha are caches written only by putEntry (src/store.ts) whenever the file changes:
-- html is the rendered text (a page view does no markdown work), sha the file's sha256 (the CLI's
-- sync compares it without reading bodies). deleted_at NULL: listed. Set: in the bin, hidden
-- everywhere public; the cron purges it 30 days later.
CREATE TABLE entries (
  id         TEXT PRIMARY KEY,
  head       TEXT NOT NULL,
  body       TEXT NOT NULL,
  html       TEXT NOT NULL,
  sha        TEXT NOT NULL,
  deleted_at TEXT
) WITHOUT ROWID;

-- Licence texts that travel with copied seeds (the license_file an entry names).
CREATE TABLE licenses (
  path TEXT PRIMARY KEY, -- licenses/<owner>__<repo>.txt
  text TEXT NOT NULL
) WITHOUT ROWID;

-- One counter, raised by any change to the list or the licences. The public list and the sync
-- index are cached per version, so a change shows on the next page view everywhere while an
-- ordinary view reads this one row instead of every entry.
CREATE TABLE catalog (
  one     INTEGER PRIMARY KEY CHECK (one = 1),
  version INTEGER NOT NULL
);
INSERT INTO catalog (one, version) VALUES (1, 1);

CREATE TRIGGER entries_ins AFTER INSERT ON entries BEGIN UPDATE catalog SET version = version + 1; END;
CREATE TRIGGER entries_upd AFTER UPDATE ON entries BEGIN UPDATE catalog SET version = version + 1; END;
CREATE TRIGGER entries_del AFTER DELETE ON entries BEGIN UPDATE catalog SET version = version + 1; END;
CREATE TRIGGER licenses_ins AFTER INSERT ON licenses BEGIN UPDATE catalog SET version = version + 1; END;
CREATE TRIGGER licenses_upd AFTER UPDATE ON licenses BEGIN UPDATE catalog SET version = version + 1; END;

-- texts keeps only what the re-read needs (checked_at, error, held_*, dismissed_hash). The live
-- copy now lives in the entry's file; the cron folds any row still holding live_* into its
-- entry once and clears them (src/follow.ts foldLegacy). failed_at moves to the file's
-- read_failed_at.

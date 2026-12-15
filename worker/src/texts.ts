// Pure decisions about followed texts: what a fetched source becomes, and what happens when a
// source changes. No I/O here; follow.ts does the fetching and storing.

export const MAX_BYTES = 256 * 1024;

// rawURL maps a GitHub page link to the file's raw text; other https links are read as they are.
export function rawURL(link: string): string {
  const m = /^https:\/\/github\.com\/([^/]+)\/([^/]+)\/blob\/(.+)$/.exec(link);
  return m ? `https://raw.githubusercontent.com/${m[1]}/${m[2]}/${m[3]}` : link;
}

export function followable(link: string): boolean {
  try {
    const u = new URL(link);
    return u.protocol === "https:" && u.host !== "" && !u.username && !u.password && link.length <= 2048;
  } catch {
    return false;
  }
}

// bodyOf normalises line endings and drops the source's own front matter, matching
// internal/source.Parse in Go. Returns null when nothing is left.
export function bodyOf(text: string): string | null {
  let t = text.replace(/\r\n?/g, "\n");
  if (t.startsWith("---\n")) {
    const end = t.indexOf("\n---", 4);
    if (end >= 0) {
      const rest = t.slice(end + 4);
      const nl = rest.indexOf("\n");
      t = nl >= 0 ? rest.slice(nl + 1) : "";
    }
  }
  t = t.replace(/^\n+|\n+$/g, "");
  return t.trim() === "" ? null : t;
}

export async function textHash(body: string): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(body.replace(/^\n+|\n+$/g, "")));
  return "sha256:" + [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// What to do with a source whose text no longer matches the live copy.
export type Change =
  | { kind: "adopt" } // the new text goes live now
  | { kind: "hold" } // keep the live text; the new one waits for the owner (mysterion pending)
  | { kind: "pin" }; // keep the live text; ignore the new one

// onSourceChange is the one place the update policy lives. The owner decided (2026-12-11): a link
// follows its source, so a new text goes live at once and the votes stay. "hold" (wait for the
// owner, `mysterion pending`) and "pin" stay supported by the stored data, so that rule can come
// back as a change to this function only.
export function onSourceChange(_c: { votes: number }): Change {
  return { kind: "adopt" };
}

// One followed entry's row in the texts table: what the re-read needs between runs. The text
// itself (hash, read and change times, failure time) lives in the entry's file.
export type TextRow = {
  prompt_id: string;
  checked_at: string;
  error: string | null;
  held_hash: string | null;
  held_body: string | null;
  held_read_at: string | null;
  dismissed_hash: string | null;
};

/** The followed text as the entry's file states it (library.Followed). */
export type Current = { hash: string; readAt: string; changedAt: string | null; failedAt: string | null };
/** A new state for the entry's text: same body unless body is given. */
export type NextText = Current & { body?: string };

export type Read = { kind: "ok"; body: string; hash: string } | { kind: "failed"; error: string };
export type Outcome = "failed" | "unchanged" | "adopted" | "held" | "pinned";

const empty = (id: string, now: string): TextRow => ({
  prompt_id: id, checked_at: now, error: null, held_hash: null, held_body: null, held_read_at: null, dismissed_hash: null,
});

// afterRead is what one re-read of a source does: the texts row to store and, when the entry's
// file must change, its new text (null: the file stays as it is). A failed read keeps the text
// and marks when reading first failed; a text equal to the current one clears any held change
// and the failure mark; a different text goes through onSourceChange, except one the owner
// already turned down, which stays out.
export function afterRead(
  prev: TextRow | null,
  id: string,
  cur: Current,
  read: Read,
  votes: number,
  now: string,
  policy: (c: { votes: number }) => Change = onSourceChange,
): { row: TextRow; text: NextText | null; outcome: Outcome } {
  const base = { ...(prev ?? empty(id, now)), checked_at: now };
  if (read.kind === "failed") return { row: { ...base, error: read.error }, text: cur.failedAt ? null : { ...cur, failedAt: now }, outcome: "failed" };
  const ok = { ...base, error: null };
  const noHeld = { held_hash: null, held_body: null, held_read_at: null };
  const recovered = cur.failedAt ? { ...cur, failedAt: null } : null;
  if (read.hash === cur.hash) return { row: { ...ok, ...noHeld }, text: recovered, outcome: "unchanged" };
  const change: Change = read.hash === prev?.dismissed_hash ? { kind: "pin" } : policy({ votes });
  switch (change.kind) {
    case "adopt":
      return { row: { ...ok, ...noHeld }, text: { hash: read.hash, readAt: now, changedAt: now, failedAt: null, body: read.body }, outcome: "adopted" };
    case "hold":
      return {
        row: { ...ok, held_hash: read.hash, held_body: read.body, held_read_at: prev?.held_hash === read.hash ? prev.held_read_at : now },
        text: recovered,
        outcome: "held",
      };
    case "pin":
      return { row: { ...ok, ...noHeld }, text: recovered, outcome: "pinned" };
  }
}

// approveHeld makes a held text live; rejectHeld turns it down so it is not held again.
// Both return null when there is nothing held.
export function approveHeld(row: TextRow): { row: TextRow; text: NextText } | null {
  if (!row.held_hash || row.held_body === null || !row.held_read_at) return null;
  return {
    row: { ...row, held_hash: null, held_body: null, held_read_at: null },
    text: { hash: row.held_hash, readAt: row.held_read_at, changedAt: row.held_read_at, failedAt: null, body: row.held_body },
  };
}
export function rejectHeld(row: TextRow): TextRow | null {
  if (!row.held_hash) return null;
  return { ...row, dismissed_hash: row.held_hash, held_hash: null, held_body: null, held_read_at: null };
}

// A texts row as an older Worker stored it: the live copy sat here, beside the copy built into
// the page. foldLegacy turns one into the entry's new text and a row without it (null: nothing
// to fold), so the file becomes the one place the text lives.
export type LegacyRow = TextRow & {
  failed_at: string | null;
  live_hash: string | null;
  live_body: string | null;
  live_read_at: string | null;
};
export function foldLegacy(old: LegacyRow, cur: Current): { row: TextRow; text: NextText | null } | null {
  if (!old.live_hash || old.live_body === null || !old.live_read_at) return null;
  const row: TextRow = { prompt_id: old.prompt_id, checked_at: old.checked_at, error: old.error, held_hash: old.held_hash, held_body: old.held_body, held_read_at: old.held_read_at, dismissed_hash: old.dismissed_hash };
  if (old.live_hash === cur.hash) return { row, text: null };
  return { row, text: { hash: old.live_hash, readAt: old.live_read_at, changedAt: old.live_read_at, failedAt: old.failed_at, body: old.live_body } };
}

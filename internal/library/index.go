package library

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The index lets a command answer without reading every file. It holds each entry without its
// body, flat (no interfaces, so it decodes fast), keyed by the file's name, size and time, and
// each entry's distinct lower-cased words for search in a second file that is mapped, not read.
// The files stay the only source of truth; the index can be deleted at any time.
//
// It is trusted while the library folder's own change time is what it recorded: adding,
// deleting or renaming a file changes that, and Mysterion writes every file by rename. A file
// edited in place by hand is caught when Get reads it (its size or time no longer match), which
// drops the index so the next command rebuilds it.
//
// Search stays exact: a query word holds no whitespace, so it occurs in an entry's text
// exactly when it occurs inside one of the text's whitespace-separated words.

const indexVersion = 4

// logLimit is how many log lines a load folds back into the full file.
const logLimit = 256

// fileKey says a file (or the folder) is unchanged since it was indexed.
type fileKey struct {
	Size int64
	Mod  int64 // modification time, nanoseconds
}

func keyOf(fi os.FileInfo) fileKey { return fileKey{fi.Size(), fi.ModTime().UnixNano()} }

// indexed is one file in the index: its entry without the body, or why it was refused.
type indexed struct {
	Name    string
	FromLog bool // set on load for records the log replaced or added: not in the vocabulary
	Key     fileKey
	Refuse  string // decode refusal reason; the entry fields are empty then
	WOff    int64  // its words in the words file
	WLen    int64

	ID, Title, Author, Summary, Kind, Category, Source, Digest string
	NeedsFiles                                                 bool
	Seed                                                       bool // else Contributed
	EngCount                                                   int64
	EngMetric, EngURL, EngDate                                 string
	License                                                    byte // 0 none, 1 copied, 2 link-only
	SPDX, LicenseFile                                          string
	Text                                                       byte // 0 pasted, 1 followed, 2 withheld
	Hash                                                       string
	ReadAt, ChangedAt, FailedAt                                int64
}

type indexFile struct {
	Version int
	Gen     int64 // changes with every full write; a log line from another generation is ignored
	LogN    int   // log lines applied on top of the full file
	Dir     string
	DirKey  fileKey
	Words   int64 // size of the words file this meta was written with
	Files   []indexed
}

func flatten(name string, key fileKey, e Entry) indexed {
	r := indexed{Name: name, Key: key, ID: string(e.ID), Title: e.Title, Author: e.Author, Summary: e.Summary, Kind: string(e.Kind),
		Category: string(e.Category), Source: e.Source, Digest: TextHash(e.Body), NeedsFiles: e.NeedsFiles}
	if s, ok := e.Origin.(Seed); ok {
		r.Seed, r.EngCount, r.EngMetric, r.EngURL, r.EngDate = true, s.Engagement.Count, s.Engagement.Metric, s.Engagement.URL, s.Engagement.Date
		switch l := s.License.(type) {
		case Copied:
			r.License, r.SPDX, r.LicenseFile = 1, l.SPDX, l.File
		case LinkOnly:
			r.License = 2
		}
	}
	switch t := e.Text.(type) {
	case Followed:
		r.Text, r.Hash = 1, t.Hash
		r.ReadAt, r.ChangedAt, r.FailedAt = nanos(t.ReadAt), nanos(t.ChangedAt), nanos(t.FailedAt)
	case Withheld:
		r.Text = 2
	}
	return r
}

// engagement is the entry's engagement count, as Entry.EngagementCount.
func (r *indexed) engagement() int64 {
	if r.Seed {
		return r.EngCount
	}
	return 0
}

func (r indexed) entry() Entry {
	e := Entry{ID: ID(r.ID), Title: r.Title, Author: r.Author, Summary: r.Summary, Kind: Kind(r.Kind), Category: Category(r.Category),
		Source: r.Source, Digest: r.Digest, NeedsFiles: r.NeedsFiles, Origin: Contributed{}, Text: Pasted{}}
	if r.Seed {
		s := Seed{Engagement: Engagement{r.EngCount, r.EngMetric, r.EngURL, r.EngDate}}
		switch r.License {
		case 1:
			s.License = Copied{SPDX: r.SPDX, File: r.LicenseFile}
		case 2:
			s.License = LinkOnly{}
		}
		e.Origin = s
	}
	switch r.Text {
	case 1:
		e.Text = Followed{Hash: r.Hash, ReadAt: unnanos(r.ReadAt), ChangedAt: unnanos(r.ChangedAt), FailedAt: unnanos(r.FailedAt)}
	case 2:
		e.Text = Withheld{}
	}
	return e
}

func nanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func unnanos(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

// index is a library's index as loaded: where it lives and what it holds.
type index struct {
	meta, words string
	file        indexFile
}

// indexPaths are where the index of dir lives: in the user's cache folder, one per library.
func indexPaths(dir string) (meta, words string, ok bool) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "", false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	h := sha256.Sum256([]byte(abs))
	base := filepath.Join(cache, "mysterion", "index-"+hex.EncodeToString(h[:8]))
	return base + ".gob", base + ".words", true
}

// The meta file is little-endian binary: a header, then one record per file. It is mapped,
// and every string points into the mapping, so loading allocates almost nothing.
const indexMagic = "MZIX"

func readIndex(path, dir string) (indexFile, bool) {
	data, ok := mapFile(path, -1)
	if !ok {
		return indexFile{}, false
	}
	r := reader{s: data}
	if r.str4() != indexMagic || r.i64() != indexVersion {
		return indexFile{}, false
	}
	idx := indexFile{Version: indexVersion, Gen: r.i64()}
	if r.str() != dir {
		return indexFile{}, false
	}
	idx.Dir, idx.DirKey, idx.Words = dir, fileKey{r.i64(), r.i64()}, r.i64()
	n := r.i64()
	if r.bad || n < 0 || n > int64(len(data)) {
		return indexFile{}, false
	}
	idx.Files = make([]indexed, n)
	for i := range idx.Files {
		idx.Files[i] = r.rec()
	}
	if r.bad {
		return indexFile{}, false
	}
	// Then the log: one line per file Mysterion wrote since, each with the folder's new time.
	if log, ok := mapFile(path+".log", -1); ok {
		var at map[string]int
		lr := reader{s: log}
		for len(lr.s) > 0 {
			gen, rec := lr.i64(), lr.rec()
			dirKey, words := fileKey{lr.i64(), lr.i64()}, lr.i64()
			if lr.bad || gen != idx.Gen {
				break
			}
			if at == nil {
				at = make(map[string]int, len(idx.Files))
				for i, f := range idx.Files {
					at[f.Name] = i
				}
			}
			rec.FromLog = true
			if i, ok := at[rec.Name]; ok {
				idx.Files[i] = rec
			} else {
				at[rec.Name] = len(idx.Files)
				idx.Files = append(idx.Files, rec)
			}
			idx.DirKey, idx.Words = dirKey, words
			idx.LogN++
		}
	}
	return idx, true
}

func (r *reader) rec() indexed {
	var f indexed
	f.Name, f.Key, f.Refuse, f.WOff, f.WLen = r.str(), fileKey{r.i64(), r.i64()}, r.str(), r.i64(), r.i64()
	f.ID, f.Title, f.Author, f.Summary, f.Kind, f.Category, f.Source, f.Digest = r.str(), r.str(), r.str(), r.str(), r.str(), r.str(), r.str(), r.str()
	f.NeedsFiles, f.Seed, f.EngCount = r.byte() == 1, r.byte() == 1, r.i64()
	f.EngMetric, f.EngURL, f.EngDate = r.str(), r.str(), r.str()
	f.License, f.SPDX, f.LicenseFile = r.byte(), r.str(), r.str()
	f.Text, f.Hash = r.byte(), r.str()
	f.ReadAt, f.ChangedAt, f.FailedAt = r.i64(), r.i64(), r.i64()
	return f
}

type reader struct {
	s   string
	bad bool
}

func (r *reader) take(n int64) string {
	if r.bad || n < 0 || n > int64(len(r.s)) {
		r.bad = true
		return ""
	}
	v := r.s[:n]
	r.s = r.s[n:]
	return v
}
func (r *reader) str4() string { return r.take(4) }
func (r *reader) i64() int64 {
	b := r.take(8)
	if len(b) < 8 {
		return 0
	}
	return int64(uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
		uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56)
}
func (r *reader) byte() byte {
	b := r.take(1)
	if b == "" {
		return 0
	}
	return b[0]
}
func (r *reader) str() string { return r.take(r.i64()) }

type writer struct{ b bytes.Buffer }

func (w *writer) i64(v int64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(v))
	w.b.Write(b[:])
}
func (w *writer) str(s string) {
	w.i64(int64(len(s)))
	w.b.WriteString(s)
}
func (w *writer) flag(v bool) {
	if v {
		w.b.WriteByte(1)
	} else {
		w.b.WriteByte(0)
	}
}

// save writes the whole meta file aside, renames it in and empties the log. Failing only
// costs speed next time.
func (x *index) save() {
	var g [8]byte
	rand.Read(g[:])
	x.file.Gen, x.file.LogN = int64(binary.LittleEndian.Uint64(g[:])), 0
	var w writer
	w.b.Grow(256 * len(x.file.Files))
	w.b.WriteString(indexMagic)
	w.i64(indexVersion)
	w.i64(x.file.Gen)
	w.str(x.file.Dir)
	w.i64(x.file.DirKey.Size)
	w.i64(x.file.DirKey.Mod)
	w.i64(x.file.Words)
	w.i64(int64(len(x.file.Files)))
	for _, f := range x.file.Files {
		w.rec(f)
	}
	if writeAside(x.meta, w.b.Bytes()) == nil {
		os.Remove(x.meta + ".log")
	}
}

// saveAll writes the full meta file and the vocabulary of words (one string per record).
func (x *index) saveAll(words []string) {
	x.save()
	if writeVocab(x.meta+".vocab", x.file.Gen, words) != nil {
		os.Remove(x.meta + ".vocab")
	}
}

// allWords is every record's words, read from the words file.
func (x *index) allWords() ([]string, bool) {
	all, ok := mapFile(x.words, x.file.Words, false)
	if !ok && x.file.Words > 0 {
		return nil, false
	}
	ws := make([]string, len(x.file.Files))
	for i, r := range x.file.Files {
		if r.Refuse == "" {
			if r.WOff < 0 || r.WOff+r.WLen > int64(len(all)) {
				return nil, false
			}
			ws[i] = all[r.WOff : r.WOff+r.WLen]
		}
	}
	return ws, true
}

// logWrite records one file Mysterion wrote, as one append to the log.
func (x *index) logWrite(f indexed) error {
	var w writer
	w.i64(x.file.Gen)
	w.rec(f)
	w.i64(x.file.DirKey.Size)
	w.i64(x.file.DirKey.Mod)
	w.i64(x.file.Words)
	lf, err := os.OpenFile(x.meta+".log", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := lf.Write(w.b.Bytes()); err != nil {
		lf.Close()
		return err
	}
	x.file.LogN++
	return lf.Close()
}

func (w *writer) rec(f indexed) {
	w.str(f.Name)
	w.i64(f.Key.Size)
	w.i64(f.Key.Mod)
	w.str(f.Refuse)
	w.i64(f.WOff)
	w.i64(f.WLen)
	for _, v := range []string{f.ID, f.Title, f.Author, f.Summary, f.Kind, f.Category, f.Source, f.Digest} {
		w.str(v)
	}
	w.flag(f.NeedsFiles)
	w.flag(f.Seed)
	w.i64(f.EngCount)
	w.str(f.EngMetric)
	w.str(f.EngURL)
	w.str(f.EngDate)
	w.b.WriteByte(f.License)
	w.str(f.SPDX)
	w.str(f.LicenseFile)
	w.b.WriteByte(f.Text)
	w.str(f.Hash)
	w.i64(f.ReadAt)
	w.i64(f.ChangedAt)
	w.i64(f.FailedAt)
}

// appendWords adds words to the end of the words file and returns where they start. The file
// only grows (old words stay, unreferenced) until a rebuild that changes most entries.
func (x *index) appendWords(ws []string) (int64, error) {
	f, err := os.OpenFile(x.words, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if fi.Size() != x.file.Words { // written by someone else since: start a new file (never
		// truncate: another process may have this one mapped)
		os.Remove(x.words)
		x.file.Words = 0
		return -1, nil
	}
	w := bufio.NewWriterSize(f, 1<<20)
	for _, s := range ws {
		w.WriteString(s)
	}
	if err := w.Flush(); err != nil {
		return 0, err
	}
	start := x.file.Words
	for _, s := range ws {
		x.file.Words += int64(len(s))
	}
	return start, nil
}

// mapWords maps the first size bytes of the words file.
func mapWords(path string, size int64) (string, bool) {
	if size == 0 {
		return "", true
	}
	return mapFile(path, size, false)
}

// mapFile maps a file read-only, all of it when size is -1, faulting its pages in up front.
// The mapping lives as long as the process; a file replaced by rename keeps its old pages.
func mapFile(path string, size int64, populate ...bool) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() < size || fi.Size() == 0 {
		return "", false
	}
	if size < 0 {
		size = fi.Size()
	}
	return mapOpen(f, size, len(populate) == 0 || populate[0])
}

func writeAside(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// wordsOf is the distinct lower-cased whitespace-separated words of an entry's searchable text.
func wordsOf(e Entry) string {
	hay := strings.ToLower(e.Title + "\n" + e.Author + "\n" + e.Summary + "\n" + string(e.Category) + "\n" + string(e.ID) + "\n" + e.Body)
	seen := map[string]struct{}{}
	var b strings.Builder
	for _, w := range strings.Fields(hay) {
		if _, ok := seen[w]; ok {
			continue
		}
		seen[w] = struct{}{}
		b.WriteString(w)
		b.WriteByte('\n')
	}
	return b.String()
}

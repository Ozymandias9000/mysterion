package library

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Library is one directory of markdown entries. The list of entries is loaded when first asked
// for (Entries), so a command about one entry reads just that file (Get).
type Library struct {
	Dir string
	opt LoadOptions

	loaded  bool
	err     error
	recs    []indexed // the list as the index holds it; entries are built from it on demand
	entries []Entry
	refused []*DecodeError
	byID    map[ID]int
	keys    []fileKey // each entry's file key as indexed
	hay     []string  // each entry's distinct lower-cased words, filled when loaded for search
	// With a vocabulary, hay holds words only for dirty entries (written since the vocabulary).
	vocab    *vocab
	recEntry []int32 // record number in the full index → entry number, -1 when refused
	dirty    []bool

	idx     *index // the index while it is current; nil when unread, stale or unusable
	idxRead bool

	mu   sync.Mutex
	full map[ID]Entry // entries with bodies, as Get read them
}

// LoadOptions tunes what loading the list prepares.
type LoadOptions struct {
	ForSearch bool // also bring each entry's words for search
}

// Open names a library folder without reading it.
func Open(dir string, opt LoadOptions) (*Library, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, err
	}
	return &Library{Dir: dir, opt: opt}, nil
}

// Load opens a library and loads its list now.
func Load(dir string, opt LoadOptions) (*Library, error) {
	l, err := Open(dir, opt)
	if err != nil {
		return nil, err
	}
	return l, l.load()
}

// Entries is every entry that decoded, without bodies (Get reads one).
func (l *Library) Entries() []Entry {
	l.load()
	l.build()
	return l.entries
}

// build makes the entries from the records, once.
func (l *Library) build() {
	if l.entries != nil || len(l.recs) == 0 {
		return
	}
	l.entries = make([]Entry, len(l.recs))
	for i := range l.recs {
		l.entries[i] = l.recs[i].entry()
	}
}

// ids makes the id lookup from the records, once.
func (l *Library) ids() {
	if l.byID != nil {
		return
	}
	l.byID = make(map[ID]int, len(l.recs))
	for i := range l.recs {
		l.byID[ID(l.recs[i].ID)] = i
	}
}

// Refused is the files that failed to decode, once the list has been loaded.
func (l *Library) Refused() []*DecodeError { return l.refused }

// Err is why loading the list failed, if it did.
func (l *Library) Err() error { return l.err }

// load fills the list. It comes from the index while the folder is unchanged since it was
// indexed; otherwise the folder is listed and only files whose size or time changed are
// decoded again.
func (l *Library) load() error {
	if l.loaded {
		return l.err
	}
	l.loaded = true
	l.err = l.loadList()
	return l.err
}

func (l *Library) loadList() error {
	dfi, err := os.Stat(l.Dir)
	if err != nil {
		return err
	}
	dirKey := keyOf(dfi)
	metaPath, wordsPath, canIndex := indexPaths(l.Dir)
	x := &index{meta: metaPath, words: wordsPath}
	var old indexFile
	if canIndex {
		old, _ = readIndex(metaPath, l.Dir)
		if old.DirKey == dirKey && old.Files != nil {
			x.file = old
			if l.fromIndex(x) {
				if old.LogN > logLimit {
					if ws, ok := x.allWords(); ok {
						x.saveAll(ws)
					}
				}
				return nil
			}
			old = indexFile{}
		}
	}
	return l.rebuild(dirKey, x, old, canIndex)
}

func (l *Library) reset(n int) {
	l.recs, l.entries, l.byID, l.refused, l.keys, l.hay = make([]indexed, 0, n), nil, nil, nil, make([]fileKey, 0, n), nil
	if l.opt.ForSearch {
		l.hay = make([]string, 0, n)
	}
}

func (l *Library) add(r indexed, words string) {
	if r.Refuse != "" {
		l.refused = append(l.refused, &DecodeError{File: filepath.Join(l.Dir, r.Name), Reason: r.Refuse})
		return
	}
	l.recs = append(l.recs, r)
	l.keys = append(l.keys, r.Key)
	if l.opt.ForSearch {
		l.hay = append(l.hay, words)
	}
}

// fromIndex fills the list from a current index. For search it uses the vocabulary when it
// is of this generation, and reads words only for the entries written since.
func (l *Library) fromIndex(x *index) bool {
	l.reset(len(x.file.Files))
	var all string
	if l.opt.ForSearch {
		var ok bool
		if all, ok = mapWords(x.words, x.file.Words); !ok {
			return false
		}
		if v, ok := readVocab(x.meta+".vocab", x.file.Gen); ok {
			l.vocab = v
			l.recEntry = make([]int32, len(x.file.Files))
			l.dirty = make([]bool, 0, len(x.file.Files))
		}
	}
	for k, r := range x.file.Files {
		w := ""
		need := l.opt.ForSearch && r.Refuse == "" && (l.vocab == nil || r.FromLog)
		if need {
			if r.WOff < 0 || r.WOff+r.WLen > int64(len(all)) {
				return false
			}
			w = all[r.WOff : r.WOff+r.WLen]
		}
		if l.vocab != nil {
			l.recEntry[k] = -1
			if r.Refuse == "" {
				l.recEntry[k] = int32(len(l.recs))
				l.dirty = append(l.dirty, r.FromLog)
			}
		}
		l.add(r, w)
	}
	l.idx, l.idxRead = x, true
	return true
}

// rebuild lists the folder, reuses what old says of unchanged files, decodes the rest and
// saves the index.
func (l *Library) rebuild(dirKey fileKey, x *index, old indexFile, canIndex bool) error {
	dir := l.Dir
	des, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(des))
	for _, de := range des {
		n := de.Name()
		if !de.IsDir() && strings.HasSuffix(n, ".md") && !strings.HasPrefix(n, ".") {
			names = append(names, n)
		}
	}
	recs := make([]indexed, len(names))
	var statErr error
	parallel(len(names), func(i int) {
		fi, err := os.Lstat(filepath.Join(dir, names[i]))
		if err != nil {
			statErr = err
			return
		}
		recs[i] = indexed{Name: names[i], Key: keyOf(fi)}
	})
	if statErr != nil {
		return statErr
	}
	prev := make(map[string]indexed, len(old.Files))
	for _, r := range old.Files {
		prev[r.Name] = r
	}
	x.file = indexFile{Dir: dir, DirKey: dirKey, Words: old.Words}
	var miss []int
	live := int64(0)
	for i := range recs {
		if r, ok := prev[recs[i].Name]; ok && r.Key == recs[i].Key {
			recs[i] = r
			live += r.WLen
		} else {
			miss = append(miss, i)
		}
	}
	if old.Words > 2*live+1<<20 { // mostly stale words: start the words file over
		x.file.Words = 0
		os.Remove(x.words)
	}
	if x.file.Words == 0 { // no words to reuse: decode the kept entries too
		for i := range recs {
			if recs[i].ID != "" {
				miss = append(miss, i)
			}
		}
	}
	words := make([]string, len(recs))
	parallel(len(miss), func(k int) {
		i := miss[k]
		name, key := recs[i].Name, recs[i].Key
		e, err := decodeFile(dir, name)
		var de *DecodeError
		switch {
		case errors.As(err, &de):
			recs[i] = indexed{Name: name, Key: key, Refuse: de.Reason}
		case err != nil:
			recs[i] = indexed{Name: name, Key: key, Refuse: err.Error()}
		default:
			recs[i] = flatten(name, key, e)
			words[i] = wordsOf(e)
		}
	})
	if canIndex {
		os.MkdirAll(filepath.Dir(x.meta), 0o755)
		ws := make([]string, len(miss))
		for k, i := range miss {
			ws[k] = words[i]
		}
		off, err := x.appendWords(ws)
		if err == nil && off < 0 { // the words file was not what the index said: rewrite it whole
			return l.rebuild(dirKey, x, indexFile{}, canIndex)
		}
		if err == nil {
			for _, i := range miss {
				recs[i].WOff, recs[i].WLen = off, int64(len(words[i]))
				off += int64(len(words[i]))
			}
			x.file.Files = recs
			if ws, ok := x.allWords(); ok {
				x.saveAll(ws)
			} else {
				x.save()
			}
			l.idx = x
		}
	}
	l.idxRead = true
	var all string
	if l.opt.ForSearch && l.idx != nil {
		all, _ = mapWords(x.words, x.file.Words)
	}
	l.reset(len(recs))
	for i, r := range recs {
		w := words[i]
		if l.opt.ForSearch && w == "" && r.Refuse == "" && r.WOff+r.WLen <= int64(len(all)) {
			w = all[r.WOff : r.WOff+r.WLen]
		}
		l.add(r, w)
	}
	return nil
}

// index is the index while it is current (the folder unchanged since it was written), read
// without building the list. A single-entry command uses it to keep the index current.
func (l *Library) index() *index {
	if l.idxRead {
		return l.idx
	}
	l.idxRead = true
	meta, words, ok := indexPaths(l.Dir)
	if !ok {
		return nil
	}
	dfi, err := os.Stat(l.Dir)
	if err != nil {
		return nil
	}
	if f, ok := readIndex(meta, l.Dir); ok && f.DirKey == keyOf(dfi) {
		l.idx = &index{meta: meta, words: words, file: f}
	}
	return l.idx
}

// dropIndex deletes a stale index so the next command rebuilds it.
func (l *Library) dropIndex() {
	if l.idx != nil {
		os.Remove(l.idx.meta)
		l.idx = nil
	}
}

// decodeFile reads and decodes one entry file, body included.
func decodeFile(dir, name string) (Entry, error) {
	path := filepath.Join(dir, name)
	id, ok := ParseID(strings.TrimSuffix(name, ".md"))
	if !ok {
		return Entry{}, &DecodeError{File: path, Reason: "file name must be lowercase letters, digits and dashes"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, &DecodeError{File: path, Reason: err.Error()}
	}
	return Decode(id, path, data)
}

// parallel runs f(0..n-1) over all CPUs.
func parallel(n int, f func(int)) {
	workers := min(runtime.GOMAXPROCS(0), n)
	var wg sync.WaitGroup
	var next atomic.Int64
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1) - 1); i < n; i = int(next.Add(1) - 1) {
				f(i)
			}
		}()
	}
	wg.Wait()
}

// containsWordLower reports whether lower-cased s contains w at word/hyphen boundaries.
func containsWordLower(s, w string) bool {
	sl := strings.ToLower(s)
	i := 0
	for {
		idx := strings.Index(sl[i:], w)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(w)
		leftOK := start == 0 || !isAlnumByte(sl[start-1])
		rightOK := end == len(sl) || !isAlnumByte(sl[end])
		if leftOK && rightOK {
			return true
		}
		i = start + 1
	}
}

func isAlnumByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

// containsLower reports whether lower-cased s contains w (already lower-cased), without
// building the lower-cased copy when s is ASCII.
func containsLower(s, w string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return strings.Contains(strings.ToLower(s), w)
		}
	}
	for i := 0; i+len(w) <= len(s); i++ {
		j := 0
		for ; j < len(w); j++ {
			c := s[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != w[j] {
				break
			}
		}
		if j == len(w) {
			return true
		}
	}
	return false
}

// Get finds an entry by id, with its body read from its file (once per Library).
func (l *Library) Get(id ID) (Entry, bool) {
	if l.loaded {
		l.ids()
		i, ok := l.byID[id]
		if !ok {
			return Entry{}, false
		}
		if l.recs[i].Digest == "" { // built in memory, body and all
			return l.recs[i].entry(), true
		}
	} else if _, ok := ParseID(string(id)); !ok {
		return Entry{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.full[id]; ok {
		return e, true
	}
	e, err := decodeFile(l.Dir, string(id)+".md")
	if err != nil {
		return Entry{}, false
	}
	// A file edited in place by hand does not change the folder's time: when its size or time
	// differ from the index, drop the index so the next command rebuilds it.
	if fi, err := os.Lstat(l.Path(id)); err == nil {
		if want, ok := l.indexedKey(id); ok && want != keyOf(fi) {
			l.dropIndex()
		}
	}
	if l.full == nil {
		l.full = map[ID]Entry{}
	}
	l.full[id] = e
	return e, true
}

// indexedKey is the file key the index holds for an entry, when there is a current index.
func (l *Library) indexedKey(id ID) (fileKey, bool) {
	if l.loaded {
		l.ids()
		if i, ok := l.byID[id]; ok && l.idx != nil && i < len(l.keys) {
			return l.keys[i], true
		}
		return fileKey{}, false
	}
	x := l.index()
	if x == nil {
		return fileKey{}, false
	}
	name := string(id) + ".md"
	for _, r := range x.file.Files {
		if r.Name == name {
			return r.Key, true
		}
	}
	return fileKey{}, false
}

// Path is where an entry's file lives (or would live).
func (l *Library) Path(id ID) string { return filepath.Join(l.Dir, string(id)+".md") }

// Counts maps an entry to its public vote count (a cached copy of the Worker's tallies).
type Counts map[ID]int64

// Rank orders entries: public votes, then seed engagement, then id. Pure.
func Rank(entries []Entry, counts Counts) []Entry {
	keys := rankKeys(entries, nil, counts)
	sortKeys(keys)
	out := make([]Entry, len(keys))
	for k := range keys {
		out[k] = entries[keys[k].i]
	}
	return out
}

// RankedIDs is every entry's id, best first, without building the entries.
func (l *Library) RankedIDs(counts Counts) []ID {
	l.load()
	if l.recs == nil {
		es := Rank(l.entries, counts)
		ids := make([]ID, len(es))
		for i, e := range es {
			ids[i] = e.ID
		}
		return ids
	}
	keys := make([]rankKey, len(l.recs))
	for i := range l.recs {
		r := &l.recs[i]
		keys[i] = rankKey{0, counts[ID(r.ID)], r.engagement(), ID(r.ID), i}
	}
	sortKeys(keys)
	ids := make([]ID, len(keys))
	for i := range keys {
		ids[i] = keys[i].id
	}
	return ids
}

// rankKey is what orders entries: query score, then votes, then engagement, then id.
type rankKey struct {
	score      int
	votes, eng int64
	id         ID
	i          int
}

// rankKeys keys the entries at idx (all entries when idx is nil).
func rankKeys(entries []Entry, idx []int, counts Counts) []rankKey {
	if idx == nil {
		idx = make([]int, len(entries))
		for i := range idx {
			idx[i] = i
		}
	}
	keys := make([]rankKey, len(idx))
	for k, i := range idx {
		e := &entries[i]
		keys[k] = rankKey{0, counts[e.ID], e.EngagementCount(), e.ID, i}
	}
	return keys
}

func sortKeys(keys []rankKey) {
	slices.SortFunc(keys, func(a, b rankKey) int {
		switch {
		case a.score != b.score:
			return cmp.Compare(b.score, a.score)
		case a.votes != b.votes:
			return cmp.Compare(b.votes, a.votes)
		case a.eng != b.eng:
			return cmp.Compare(b.eng, a.eng)
		}
		return strings.Compare(string(a.id), string(b.id))
	})
}

// Filter narrows a search.
type Filter struct {
	Query    string
	Category Category // "" means any
	Kind     Kind     // "" means any
}

// Search returns matching entries, best first. Every query word must appear somewhere
// (title, summary, category, id or body); title and summary hits rank higher.
func (l *Library) Search(f Filter, counts Counts) []Entry {
	out, _ := l.SearchN(f, counts, 0)
	return out
}

// SearchN is Search keeping the best limit results (all when limit is 0), and the number of
// matches. It works on the index records and builds entries only for what it returns.
func (l *Library) SearchN(f Filter, counts Counts, limit int) ([]Entry, int) {
	words := strings.Fields(strings.ToLower(f.Query))
	l.load()
	recs := l.recs
	// With a vocabulary, each query word's entries come from the words that contain it.
	var match [][]bool
	if l.vocab != nil && len(words) > 0 {
		match = make([][]bool, len(words))
		for k, w := range words {
			m := make([]bool, len(recs))
			l.vocab.match(w, func(rec uint32) {
				if int(rec) < len(l.recEntry) {
					if e := l.recEntry[rec]; e >= 0 && !l.dirty[e] {
						m[e] = true
					}
				}
			})
			match[k] = m
		}
	}
	if len(words) > 0 && match == nil && l.hay == nil {
		l.ids() // the text is read through Get below; build its lookup before going parallel
	}
	// Each entry is matched on its own, so the work is spread over all CPUs.
	scores := make([]int, len(recs)) // -1 is no match
	parallel(len(recs), func(i int) {
		e := &recs[i]
		if (f.Category != "" && e.Category != string(f.Category)) || (f.Kind != "" && e.Kind != string(f.Kind)) {
			scores[i] = -1
			return
		}
		if len(words) == 0 {
			return
		}
		fromVocab := match != nil && !l.dirty[i]
		var hay string
		switch {
		case fromVocab:
		case l.hay != nil:
			hay = l.hay[i]
		default: // not loaded for search: read the text
			if full, ok := l.Get(ID(e.ID)); ok {
				hay = wordsOf(full)
			}
		}
		for k, w := range words {
			if fromVocab && !match[k][i] || !fromVocab && !strings.Contains(hay, w) {
				scores[i] = -1
				return
			}
		}
		score := 0
		for _, w := range words {
			switch {
			case strings.EqualFold(e.ID, w):
				score += 12
			case containsWordLower(e.ID, w):
				score += 9
			case containsWordLower(e.Title, w):
				score += 7
			case containsWordLower(e.Summary, w):
				score += 5
			case containsLower(e.ID, w):
				score += 3
			case containsLower(e.Title, w):
				score += 2
			case containsLower(e.Summary, w):
				score += 2
			default:
				score++
			}
		}
		scores[i] = score
	})
	// Best first: query score (when there is a query), then the ranking.
	var hits []int
	for i, sc := range scores {
		if sc >= 0 {
			hits = append(hits, i)
		}
	}
	// When exact substring search finds nothing, fall back to fuzzy matching on metadata.
	if len(hits) == 0 && len(words) > 0 {
		parallel(len(recs), func(i int) {
			e := &recs[i]
			if (f.Category != "" && e.Category != string(f.Category)) || (f.Kind != "" && e.Kind != string(f.Kind)) {
				scores[i] = -1
				return
			}
			scores[i] = fuzzyScoreRecord(e, words)
		})
		for i, sc := range scores {
			if sc > 0 {
				hits = append(hits, i)
			}
		}
	}
	keys := make([]rankKey, len(hits))
	for k, i := range hits {
		r := &recs[i]
		keys[k] = rankKey{scores[i], counts[ID(r.ID)], r.engagement(), ID(r.ID), i}
	}
	sortKeys(keys)
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]Entry, len(keys))
	for k := range keys {
		if l.entries != nil {
			out[k] = l.entries[keys[k].i]
		} else {
			out[k] = recs[keys[k].i].entry()
		}
	}
	return out, len(hits)
}

// WriteEntry writes an entry atomically (temp file + rename) so readers never see half a file.
func (l *Library) WriteEntry(e Entry, mustBeNew bool) error {
	l.mu.Lock()
	delete(l.full, e.ID)
	l.mu.Unlock()
	current := false
	if x := l.index(); x != nil {
		if dfi, err := os.Stat(l.Dir); err == nil && keyOf(dfi) == x.file.DirKey {
			current = true
		}
	}
	if err := l.writeFile(e, mustBeNew); err != nil {
		return err
	}
	if current {
		l.indexWrite(e)
	} else {
		l.idx = nil
	}
	return nil
}

// indexWrite records a file Mysterion just wrote, so the next command needs no rebuild.
func (l *Library) indexWrite(e Entry) {
	x := l.idx
	name := string(e.ID) + ".md"
	fi, err1 := os.Lstat(l.Path(e.ID))
	dfi, err2 := os.Stat(l.Dir)
	w := wordsOf(e)
	off, err3 := x.appendWords([]string{w})
	if err1 != nil || err2 != nil || err3 != nil || off < 0 {
		l.dropIndex()
		return
	}
	r := flatten(name, keyOf(fi), e)
	r.WOff, r.WLen = off, int64(len(w))
	found := false
	for i := range x.file.Files {
		if x.file.Files[i].Name == name {
			x.file.Files[i], found = r, true
		}
	}
	if !found {
		x.file.Files = append(x.file.Files, r)
	}
	x.file.DirKey = keyOf(dfi)
	if x.logWrite(r) != nil {
		l.dropIndex()
	}
}

func (l *Library) writeFile(e Entry, mustBeNew bool) error {
	path := l.Path(e.ID)
	if mustBeNew {
		if _, err := os.Stat(path); err == nil {
			return fs.ErrExist
		}
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(l.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(Encode(e)); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if mustBeNew {
		// Link fails if the name was taken in the meantime; rename would overwrite.
		if err := os.Link(tmp.Name(), path); err != nil {
			os.Remove(tmp.Name())
			if errors.Is(err, fs.ErrExist) {
				return fs.ErrExist
			}
			return err
		}
		return os.Remove(tmp.Name())
	}
	return os.Rename(tmp.Name(), path)
}

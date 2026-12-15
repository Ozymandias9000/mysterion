package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mysterion/prompts"
)

// manifestName records, for each upstream file as last written, its sha256. It lets an upgrade
// or `mysterion sync` refresh or withdraw files a person has not changed while keeping the ones
// they have (classify rewrites a file).
const manifestName = ".seeds"

// syncedName marks a library that has synced from the live catalog. Once present, embedded
// prompts/ acts only as the offline fallback for fresh libraries and never overwrites synced state.
const syncedName = ".synced"

type manifest map[string]string // path -> sha256 hex

func digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func embeddedSeeds() (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(prompts.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(prompts.FS, p)
		files[p] = b
		return err
	})
	return files, err
}

func (m manifest) encode() []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(m[k] + "  " + k + "\n")
	}
	return []byte(b.String())
}

func readManifest(dir string) manifest {
	m := manifest{}
	b, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(b), "\n") {
		if h, p, ok := strings.Cut(line, "  "); ok {
			m[p] = h
		}
	}
	return m
}

// planSeeds decides which embedded files to (re)write into a library: a file is written when
// it is new to the library, or when the library still holds exactly what an earlier binary
// wrote there. A file the person changed or removed since is left alone.
func planSeeds(embedded map[string][]byte, old manifest, onDisk func(string) (string, bool)) (write []string, next manifest) {
	next = manifest{}
	for p, b := range embedded {
		want := digest(b)
		have, exists := onDisk(p)
		prev, shipped := old[p]
		switch {
		case !shipped && !exists, // new seed
			shipped && exists && have == prev && have != want: // untouched, and updated upstream
			write = append(write, p)
			next[p] = want
		case shipped && exists && have != prev: // the person changed it: keep theirs
			next[p] = prev
		case shipped && !exists: // the person removed it: keep it removed
			next[p] = prev
		default: // already current, or a file of theirs with the same name
			next[p] = have
		}
	}
	sort.Strings(write)
	return write, next
}

// withdrawnSeeds lists files an earlier binary shipped that this one no longer does, and that
// the library still holds unchanged. They leave the library; one the person changed stays.
func withdrawnSeeds(embedded map[string][]byte, old manifest, onDisk func(string) (string, bool)) []string {
	var gone []string
	for p, prev := range old {
		if _, still := embedded[p]; still {
			continue
		}
		if have, exists := onDisk(p); exists && have == prev {
			gone = append(gone, p)
		}
	}
	sort.Strings(gone)
	return gone
}

// safeSyncPath allows only top-level entry files (<id>.md) or licence texts (licenses/<name>.txt).
func safeSyncPath(p string) bool {
	if strings.Contains(p, "..") || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return false
	}
	if strings.HasSuffix(p, ".md") && !strings.Contains(p, "/") {
		return len(p) > 3
	}
	if rest, ok := strings.CutPrefix(p, "licenses/"); ok {
		return rest != "" && !strings.Contains(rest, "/")
	}
	return false
}

// planSync compares the live catalog's file digests against the local library.
// Untouched files are added, updated, or withdrawn to match the catalog; files the person
// changed or deleted locally are left alone. Withdrawn files leave the manifest so an admin
// undo restores them on the next sync.
func planSync(remote map[string]string, old manifest, onDisk func(string) (string, bool)) (fetch, remove []string, next manifest) {
	next = manifest{}
	for p, want := range remote {
		if !safeSyncPath(p) {
			continue
		}
		have, exists := onDisk(p)
		prev, tracked := old[p]
		switch {
		case !tracked && !exists, // new upstream entry, or restored after admin undo
			tracked && exists && have == prev && have != want: // untouched, updated upstream
			fetch = append(fetch, p)
			next[p] = want
		case tracked && exists && have != prev: // person changed their copy: keep theirs
			next[p] = prev
		case tracked && !exists: // person removed it locally: keep it removed
			next[p] = prev
		case !tracked && exists && have == want: // already matches upstream
			next[p] = want
		case !tracked && exists: // local file of theirs with the same name: leave untracked
		default: // tracked && exists && have == want
			next[p] = want
		}
	}
	for p, prev := range old {
		if _, listed := remote[p]; listed {
			continue
		}
		if !safeSyncPath(p) {
			continue
		}
		have, exists := onDisk(p)
		if exists && have == prev {
			remove = append(remove, p)
		}
		// Dropped from next either way: if withdrawn, an undo will restore it; if the person
		// edited it, it is now theirs and no longer tracked as an upstream seed.
	}
	sort.Strings(fetch)
	sort.Strings(remove)
	return fetch, remove, next
}

// ensureSeeded creates the library on first use and brings untouched seeds up to date after
// an upgrade. Once the library has synced with the live site, embedded prompts are not re-applied.
func ensureSeeded(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, syncedName)); err == nil {
		return nil
	}
	embedded, err := embeddedSeeds()
	if err != nil {
		return err
	}
	all := manifest{}
	for p, b := range embedded {
		all[p] = digest(b)
	}
	want := all.encode()
	cur, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err == nil && string(cur) == string(want) {
		return nil
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return seedFresh(dir, embedded, want)
	}
	onDisk := func(p string) (string, bool) {
		b, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			return "", false
		}
		return digest(b), true
	}
	old := readManifest(dir)
	write, next := planSeeds(embedded, old, onDisk)
	for _, p := range withdrawnSeeds(embedded, old, onDisk) {
		if err := os.Remove(filepath.Join(dir, p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, p := range write {
		if err := writeAtomic(filepath.Join(dir, p), embedded[p]); err != nil {
			return err
		}
	}
	return writeAtomic(filepath.Join(dir, manifestName), next.encode())
}

// seedFresh builds the whole library aside and renames it into place, so a concurrent first
// run never sees half a library.
func seedFresh(dir string, embedded map[string][]byte, man []byte) error {
	tmp := dir + ".seeding"
	os.RemoveAll(tmp)
	for p, b := range embedded {
		if err := os.MkdirAll(filepath.Join(tmp, filepath.Dir(p)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, p), b, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, manifestName), man, 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.RemoveAll(tmp)
		if _, statErr := os.Stat(dir); statErr == nil { // another process won the race
			return nil
		}
		return err
	}
	return nil
}

func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

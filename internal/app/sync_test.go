package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"mysterion/internal/library"
)

func TestPlanSync(t *testing.T) {
	remote := map[string]string{
		"added.md":          digest([]byte("new")),
		"updated.md":        digest([]byte("v2")),
		"changed.md":        digest([]byte("v2")),
		"deleted.md":        digest([]byte("v1")),
		"current.md":        digest([]byte("same")),
		"../evil.md":        digest([]byte("nope")),
		"licenses/a__b.txt": digest([]byte("MIT")),
	}
	old := manifest{
		"updated.md":            digest([]byte("v1")),
		"changed.md":            digest([]byte("v1")),
		"deleted.md":            digest([]byte("v1")),
		"current.md":            digest([]byte("same")),
		"withdrawn.md":          digest([]byte("old")),
		"withdrawn-modified.md": digest([]byte("old")),
	}
	disk := map[string]string{
		"updated.md":            digest([]byte("v1")),
		"changed.md":            digest([]byte("mine")),
		"current.md":            digest([]byte("same")),
		"withdrawn.md":          digest([]byte("old")),
		"withdrawn-modified.md": digest([]byte("mine")),
	}
	fetch, remove, next := planSync(remote, old, func(p string) (string, bool) { h, ok := disk[p]; return h, ok })
	if want := []string{"added.md", "licenses/a__b.txt", "updated.md"}; !reflect.DeepEqual(fetch, want) {
		t.Fatalf("fetch = %v, want %v", fetch, want)
	}
	if want := []string{"withdrawn.md"}; !reflect.DeepEqual(remove, want) {
		t.Fatalf("remove = %v, want %v", remove, want)
	}
	if _, ok := next["withdrawn.md"]; ok {
		t.Fatalf("withdrawn.md should leave manifest so admin undo restores it")
	}
	if _, ok := next["withdrawn-modified.md"]; ok {
		t.Fatalf("withdrawn-modified.md should leave manifest once kept as user's own")
	}
	if next["changed.md"] != old["changed.md"] {
		t.Fatalf("changed.md manifest = %q, want %q", next["changed.md"], old["changed.md"])
	}
	if next["deleted.md"] != old["deleted.md"] {
		t.Fatalf("deleted.md manifest = %q, want %q", next["deleted.md"], old["deleted.md"])
	}

	// Simulate applying the first sync on disk, then admin undoes the delete of withdrawn.md.
	disk["added.md"] = remote["added.md"]
	disk["licenses/a__b.txt"] = remote["licenses/a__b.txt"]
	disk["updated.md"] = remote["updated.md"]
	delete(disk, "withdrawn.md")
	remote["withdrawn.md"] = digest([]byte("old"))
	fetch2, remove2, _ := planSync(remote, next, func(p string) (string, bool) { h, ok := disk[p]; return h, ok })
	if want := []string{"withdrawn.md"}; !reflect.DeepEqual(fetch2, want) {
		t.Fatalf("after undo fetch = %v, want %v", fetch2, want)
	}
	if len(remove2) != 0 {
		t.Fatalf("after undo remove = %v, want empty", remove2)
	}
}

func sampleEntryFile(id, title, cat, body string) string {
	return string(library.Encode(library.Entry{
		ID:       library.ID(id),
		Title:    title,
		Author:   "Alice",
		Summary:  "Helpful summary for " + title,
		Kind:     library.KindPrompt,
		Category: library.Category(cat),
		Origin:   library.Contributed{},
		Text:     library.Pasted{},
		Body:     body,
	}))
}

func TestSyncEndToEndAndWithdrawAndUndo(t *testing.T) {
	var mu sync.Mutex
	version := int64(1)
	keepFile := sampleEntryFile("keep-me", "Keep Me", "coding", "Keep body")
	dropFile := sampleEntryFile("drop-me", "Drop Me", "review", "Drop body")
	editFile := sampleEntryFile("edit-me", "Edit Me", "coding", "Original body")
	newFile := sampleEntryFile("brand-new", "Brand New", "writing", "Fresh body")
	approvedFile := sampleEntryFile("sub-approved", "Sub Approved", "review", "Approved body")

	catalogFiles := map[string]string{
		"keep-me.md":   keepFile,
		"drop-me.md":   dropFile,
		"edit-me.md":   editFile,
		"brand-new.md": newFile,
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/votes":
			json.NewEncoder(w).Encode(map[string]any{"counts": map[string]int64{"keep-me": 7}})
		case "/api/library":
			digests := map[string]string{}
			for p, c := range catalogFiles {
				digests[p] = digest([]byte(c))
			}
			json.NewEncoder(w).Encode(map[string]any{"version": version, "files": digests})
		case "/api/library/files":
			out := map[string]string{}
			for _, p := range r.URL.Query()["path"] {
				if c, ok := catalogFiles[p]; ok {
					out[p] = c
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"files": out})
		case "/api/pending/sub1":
			if r.Method == "POST" {
				catalogFiles["sub-approved.md"] = approvedFile
				version++
				json.NewEncoder(w).Encode(map[string]any{"submission": "sub1", "id": "sub-approved"})
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	libDir := filepath.Join(tmp, "library")
	os.MkdirAll(libDir, 0o755)
	// Seed three files locally with a manifest.
	os.WriteFile(filepath.Join(libDir, "keep-me.md"), []byte(keepFile), 0o644)
	os.WriteFile(filepath.Join(libDir, "drop-me.md"), []byte(dropFile), 0o644)
	os.WriteFile(filepath.Join(libDir, "edit-me.md"), []byte(editFile), 0o644)
	m := manifest{
		"keep-me.md": digest([]byte(keepFile)),
		"drop-me.md": digest([]byte(dropFile)),
		"edit-me.md": digest([]byte(editFile)),
	}
	os.WriteFile(filepath.Join(libDir, manifestName), m.encode(), 0o644)

	t.Setenv("MYSTERION_API", srv.URL)
	t.Setenv("MYSTERION_OWNER_TOKEN", "tok")
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(tmp, "cache"))

	a, err := Open(libDir, false)
	if err != nil {
		t.Fatal(err)
	}
	// User classifies edit-me locally before admin removes both drop-me and edit-me.
	if _, err := a.Classify("edit-me", "review"); err != nil {
		t.Fatal(err)
	}

	// 1. Initial sync adds brand-new.
	res, err := a.Sync()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Added, []library.ID{"brand-new"}) {
		t.Fatalf("added = %v, want [brand-new]", res.Added)
	}
	if _, ok := a.Lib.Get("brand-new"); !ok {
		t.Fatalf("brand-new not loaded after sync")
	}

	// 2. Admin deletes drop-me and edit-me.
	mu.Lock()
	delete(catalogFiles, "drop-me.md")
	delete(catalogFiles, "edit-me.md")
	version++
	mu.Unlock()

	res, err = a.Sync()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Removed, []library.ID{"drop-me"}) {
		t.Fatalf("removed = %v, want [drop-me]", res.Removed)
	}
	if _, ok := a.Lib.Get("drop-me"); ok {
		t.Fatalf("drop-me should have been removed")
	}
	if _, ok := a.Lib.Get("edit-me"); !ok {
		t.Fatalf("edit-me was modified by user and must stay")
	}

	// 3. ensureSeeded must NOT resurrect embedded seeds once .synced exists.
	if err := ensureSeeded(libDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(libDir, "matt-code-review.md")); !os.IsNotExist(err) {
		t.Fatalf("ensureSeeded resurrected embedded seed after sync")
	}

	// 4. Admin undoes the delete of drop-me -> next sync restores it.
	mu.Lock()
	catalogFiles["drop-me.md"] = dropFile
	version++
	mu.Unlock()

	res, err = a.Sync()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Added, []library.ID{"drop-me"}) {
		t.Fatalf("after undo added = %v, want [drop-me]", res.Added)
	}
	if _, ok := a.Lib.Get("drop-me"); !ok {
		t.Fatalf("drop-me not restored after undo")
	}

	// 5. CLI Approve calls POST /api/pending/sub1 and syncs it locally.
	appRes, err := a.Approve("sub1")
	if err != nil {
		t.Fatal(err)
	}
	if appRes.Entry.ID != "sub-approved" {
		t.Fatalf("approved entry = %q, want sub-approved", appRes.Entry.ID)
	}
}

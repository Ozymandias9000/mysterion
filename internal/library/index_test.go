package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The index answers like the files: a word deep in a body is found, an edit is seen on the
// next load, a deleted file is gone, and Get brings the body back.
func TestIndexFollowsFiles(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	write := func(id, body string) {
		e := Entry{ID: ID(id), Title: "T " + id, Author: "a", Summary: "s", Kind: KindPrompt, Category: "coding", Origin: Contributed{}, Text: Pasted{}, Body: body}
		if err := os.WriteFile(filepath.Join(dir, id+".md"), Encode(e), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("one", "Alpha beta.\n\nDeep down: zebra-crossing.\n")
	write("two", "Gamma.\n")
	for round := 0; round < 2; round++ { // first builds the index, second reads it
		lib, err := Load(dir, LoadOptions{ForSearch: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := lib.Search(Filter{Query: "ZEBRA-cross"}, nil); len(got) != 1 || got[0].ID != "one" || got[0].Body != "" {
			t.Fatalf("round %d search %v", round, got)
		}
		if got := lib.Search(Filter{Query: "down: zebra"}, nil); len(got) != 1 {
			t.Fatalf("round %d two words %v", round, got)
		}
		if e, ok := lib.Get("one"); !ok || e.Body != "Alpha beta.\n\nDeep down: zebra-crossing.\n" && e.Body != "Alpha beta.\n\nDeep down: zebra-crossing." {
			t.Fatalf("Get body %q", e.Body)
		}
	}
	later := time.Now().Add(2 * time.Second)
	write("two", "Gamma and now zebra too.\n")
	os.Chtimes(filepath.Join(dir, "two.md"), later, later)
	os.Remove(filepath.Join(dir, "one.md"))
	lib, err := Load(dir, LoadOptions{}) // not for search: words read through Get
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.Entries()) != 1 {
		t.Fatalf("entries %d", len(lib.Entries()))
	}
	if got := lib.Search(Filter{Query: "zebra"}, nil); len(got) != 1 || got[0].ID != "two" {
		t.Fatalf("after edit %v", got)
	}
	e, _ := lib.Get("two")
	if lib.Entries()[0].BodyHash() != e.BodyHash() {
		t.Fatal("digest differs from the body's hash")
	}

	// Mysterion's own write keeps the index current.
	e.Title = "Renamed"
	if err := lib.WriteEntry(e, false); err != nil {
		t.Fatal(err)
	}
	if lib, _ := Load(dir, LoadOptions{ForSearch: true}); len(lib.Search(Filter{Query: "renamed"}, nil)) != 1 {
		t.Fatal("own write not seen")
	}

	// An edit in place by hand leaves the folder's time alone. Reading that entry notices
	// and drops the index, so the next load sees the edit.
	path := filepath.Join(dir, "two.md")
	data, _ := os.ReadFile(path)
	f, _ := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	f.Write([]byte(strings.Replace(string(data), "title: Renamed", "title: Hand edited", 1)))
	f.Close()
	lib, _ = Load(dir, LoadOptions{})
	if full, _ := lib.Get("two"); full.Title != "Hand edited" {
		t.Fatalf("Get title %q", full.Title)
	}
	if lib, _ := Load(dir, LoadOptions{}); lib.Entries()[0].Title != "Hand edited" {
		t.Fatalf("after self-heal: %q", lib.Entries()[0].Title)
	}
}

// Search through the vocabulary finds exactly what a scan of every entry's full text finds.
func TestVocabularyMatchesFullScan(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	src, _ := filepath.Glob("../../prompts/*.md")
	if len(src) < 50 {
		t.Skip("seeds not found")
	}
	dir := t.TempDir()
	for _, p := range src {
		b, _ := os.ReadFile(p)
		os.WriteFile(filepath.Join(dir, filepath.Base(p)), b, 0o644)
	}
	Load(dir, LoadOptions{ForSearch: true}) // builds the index and vocabulary
	lib, err := Load(dir, LoadOptions{ForSearch: true})
	if err != nil || lib.vocab == nil {
		t.Fatalf("no vocabulary: %v", err)
	}
	for _, q := range []string{"review", "code review", "test", "e", "sql", "git commit", "zzzz-none", "(", "step-by-step", "ux design", "a b c"} {
		got := map[ID]bool{}
		for _, e := range lib.Search(Filter{Query: q}, nil) {
			got[e.ID] = true
		}
		n := 0
		for _, e := range lib.Entries() {
			full, _ := lib.Get(e.ID)
			hay := strings.ToLower(full.Title + "\n" + full.Author + "\n" + full.Summary + "\n" + string(full.Category) + "\n" + string(full.ID) + "\n" + full.Body)
			all := true
			for _, w := range strings.Fields(strings.ToLower(q)) {
				all = all && strings.Contains(hay, w)
			}
			if all != got[e.ID] {
				t.Fatalf("%q: %s vocabulary %v, full scan %v", q, e.ID, got[e.ID], all)
			}
			if all {
				n++
			}
		}
		t.Logf("%q: %d matches", q, n)
	}
}

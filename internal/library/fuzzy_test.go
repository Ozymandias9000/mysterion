package library

import (
	"os"
	"path/filepath"
	"testing"
)

func seedFuzzyLib(t *testing.T) *Library {
	t.Helper()
	dir := t.TempDir()
	entries := []Entry{
		{ID: "matt-code-review", Title: "Code Review", Author: "mattpocock", Summary: "Review changes against standards and spec", Kind: KindSkill, Category: "review", Body: "Review the diff carefully.", Origin: Contributed{}, Text: Pasted{}},
		{ID: "matt-domain-modeling", Title: "Domain Modeling", Author: "mattpocock", Summary: "Build and sharpen a project domain model", Kind: KindSkill, Category: "planning", Body: "Use ubiquitous language.", Origin: Contributed{}, Text: Pasted{}},
		{ID: "matt-grilling", Title: "Grill Me", Author: "mattpocock", Summary: "Stress-test a plan or design decision", Kind: KindSkill, Category: "thinking", Body: "Ask tough questions.", Origin: Contributed{}, Text: Pasted{}},
		{ID: "superpowers-debugging", Title: "Systematic Debugging", Author: "obra", Summary: "Root cause investigation before fixes", Kind: KindSkill, Category: "debugging", Body: "Reproduce first.", Origin: Contributed{}, Text: Pasted{}},
	}
	for _, e := range entries {
		if err := os.WriteFile(filepath.Join(dir, string(e.ID)+".md"), Encode(e), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := Open(dir, LoadOptions{ForSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestFuzzySearchFallback(t *testing.T) {
	lib := seedFuzzyLib(t)

	cases := []struct {
		query string
		want  ID
	}{
		{"code reveiw", "matt-code-review"},         // transposition typo
		{"domian modling", "matt-domain-modeling"},  // two typos
		{"grillme", "matt-grilling"},                // missing space/dash
		{"debgging", "superpowers-debugging"},       // missing letter
		{"grl", "matt-grilling"},                    // subsequence on ID
	}
	for _, tc := range cases {
		got, total := lib.SearchN(Filter{Query: tc.query}, nil, 5)
		if total == 0 || got[0].ID != tc.want {
			t.Errorf("SearchN(%q) = %v (total %d), want top %q", tc.query, got, total, tc.want)
		}
	}
}

func TestSuggestIDs(t *testing.T) {
	lib := seedFuzzyLib(t)

	if m := lib.SuggestIDs("grilling", 3); len(m) == 0 || m[0].ID != "matt-grilling" || m[0].Score < 850 {
		t.Fatalf("SuggestIDs(grilling) = %+v, want matt-grilling with high score", m)
	}
	if m := lib.SuggestIDs("domain-modling", 3); len(m) == 0 || m[0].ID != "matt-domain-modeling" {
		t.Fatalf("SuggestIDs(domain-modling) = %+v, want matt-domain-modeling", m)
	}
	if s := SuggestWord("serch", []string{"search", "sync", "submit"}); len(s) == 0 || s[0] != "search" {
		t.Fatalf("SuggestWord(serch) = %v, want search", s)
	}
}

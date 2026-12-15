package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPlanSeeds(t *testing.T) {
	embedded := map[string][]byte{
		"new.md":       []byte("new"),
		"untouched.md": []byte("v2"),
		"changed.md":   []byte("v2"),
		"removed.md":   []byte("v2"),
		"current.md":   []byte("same"),
	}
	old := manifest{
		"untouched.md": digest([]byte("v1")),
		"changed.md":   digest([]byte("v1")),
		"removed.md":   digest([]byte("v1")),
		"current.md":   digest([]byte("same")),
	}
	disk := map[string]string{
		"untouched.md": digest([]byte("v1")),
		"changed.md":   digest([]byte("mine")),
		"current.md":   digest([]byte("same")),
	}
	write, next := planSeeds(embedded, old, func(p string) (string, bool) { h, ok := disk[p]; return h, ok })
	if want := []string{"new.md", "untouched.md"}; !reflect.DeepEqual(write, want) {
		t.Fatalf("write %v, want %v", write, want)
	}
	if next["changed.md"] != old["changed.md"] || next["untouched.md"] != digest([]byte("v2")) {
		t.Fatalf("manifest %v", next)
	}
}

func TestEnsureSeededUpgradesUntouchedKeepsChanged(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "library")
	if err := ensureSeeded(dir); err != nil {
		t.Fatal(err)
	}
	embedded, _ := embeddedSeeds()
	var a, b string
	for p := range embedded {
		if filepath.Ext(p) == ".md" && filepath.Dir(p) == "." {
			if a == "" {
				a = p
			} else if b == "" {
				b = p
			}
		}
	}
	// Pretend an older binary shipped "old" for both; the person then changed b.
	m := readManifest(dir)
	m[a], m[b] = digest([]byte("old")), digest([]byte("old"))
	os.WriteFile(filepath.Join(dir, manifestName), m.encode(), 0o644)
	os.WriteFile(filepath.Join(dir, a), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(dir, b), []byte("mine"), 0o644)
	if err := ensureSeeded(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, a)); string(got) != string(embedded[a]) {
		t.Fatalf("%s not refreshed", a)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, b)); string(got) != "mine" {
		t.Fatalf("%s overwritten", b)
	}
}

func TestTitleOf(t *testing.T) {
	for _, c := range []struct{ name, body, link, want string }{
		{"code-review", "# Other", "https://x/y.md", "Code review"},
		{"", "intro\n# Git ignore templates\n", "https://x/README.md", "Git ignore templates"},
		{"", "no heading", "https://x.com/a/tdd-helper/SKILL.md", "Tdd helper"},
		{"", "no heading", "https://x.com/notes.md", "Notes"},
		{"", "", "https://x.com/", ""},
	} {
		if got := titleOf(c.name, c.body, c.link); got != c.want {
			t.Errorf("titleOf(%q, %q, %q) = %q, want %q", c.name, c.body, c.link, got, c.want)
		}
	}
}

func TestWithdrawnSeeds(t *testing.T) {
	embedded := map[string][]byte{"kept.md": []byte("kept")}
	old := manifest{"kept.md": digest([]byte("kept")), "gone.md": "h1", "edited.md": "h2", "deleted.md": "h3"}
	disk := map[string]string{"kept.md": digest([]byte("kept")), "gone.md": "h1", "edited.md": "theirs", "mine.md": "x"}
	got := withdrawnSeeds(embedded, old, func(p string) (string, bool) { h, ok := disk[p]; return h, ok })
	if len(got) != 1 || got[0] != "gone.md" {
		t.Fatalf("withdrawn = %v, want only the unchanged file this binary no longer ships", got)
	}
}

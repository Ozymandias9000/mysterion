package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mysterion/internal/library"
)

func TestInferKindAndCategory(t *testing.T) {
	if got := inferKind("https://github.com/a/b/blob/HEAD/skills/x/SKILL.md", "body"); got != library.KindSkill {
		t.Fatalf("SKILL.md kind = %q", got)
	}
	if got := inferKind("https://example.com/notes.md", "---\nname: x\ndescription: y\n---\nbody"); got != library.KindSkill {
		t.Fatalf("front matter skill kind = %q", got)
	}
	if got := inferKind("https://example.com/notes.md", "plain text"); got != library.KindPrompt {
		t.Fatalf("plain kind = %q", got)
	}
	if got := inferAuthor("https://github.com/DannyMac180/skills/blob/HEAD/move-37/SKILL.md"); got != "DannyMac180" {
		t.Fatalf("author = %q", got)
	}
	if got := inferAuthor("https://raw.githubusercontent.com/obra/superpowers/HEAD/x/SKILL.md"); got != "obra" {
		t.Fatalf("raw author = %q", got)
	}
	for _, c := range []struct {
		title, summary, body string
		kind                 library.Kind
		want                 library.Category
	}{
		{"Debug a crash", "Reproduce the bug and fix the error", "", library.KindSkill, "debugging"},
		{"Build a SQL dashboard", "Query the database and chart metrics", "", library.KindSkill, "data"},
		{"Write a blog post", "Edit prose and documentation", "", library.KindSkill, "writing"},
		{"Design a landing page", "UI layout, typography and colors", "", library.KindSkill, "design"},
		{"Teach me fractions", "Tutor a student with lessons", "", library.KindSkill, "learning"},
		{"", "", "nothing to match", library.KindSkill, "agents"},
		{"", "", "nothing to match", library.KindPrompt, "thinking"},
	} {
		if got := inferCategory(c.title, c.summary, c.body, c.kind); got != c.want {
			t.Errorf("inferCategory(%q, %q, kind %s) = %s, want %s", c.title, c.summary, c.kind, got, c.want)
		}
	}
}

func TestAddInfersFieldsRefusesDuplicatesAndLinksBB(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("MYSTERION_SKILLS", "")
	t.Setenv("MYSTERION_BB_SKILLS", "")
	t.Setenv("BB_DATA_DIR", "")
	dir := filepath.Join(home, "library")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	body := "---\nname: be-ambitious\ndescription: Make a task deeper.\n---\n\n# Be ambitious\n\nRewrite a task with deeper thinking.\n"
	e, err := a.Add(NewEntry{Source: "https://github.com/DannyMac180/skills/blob/main/be-ambitious/SKILL.md", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "Be ambitious" || e.Author != "DannyMac180" || e.Kind != library.KindSkill || e.Category != "thinking" || e.Summary != "Make a task deeper." {
		t.Fatalf("inferred entry = %+v", e)
	}
	skillDir := filepath.Join(home, "data", "mysterion", "skills", "be-ambitious")
	if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
		t.Fatalf("added skill not saved: %v", err)
	}
	link := filepath.Join(home, ".bb", "skills", "be-ambitious")
	if target, err := os.Readlink(link); err != nil || target != skillDir {
		t.Fatalf("BB link = %q, %v; want %q", target, err, skillDir)
	}

	// Same GitHub source with a different ref is a duplicate.
	_, err = a.Add(NewEntry{Source: "https://github.com/DannyMac180/skills/blob/HEAD/be-ambitious/SKILL.md", Body: "---\nname: be-ambitious\ndescription: Make a task deeper.\n---\n\n# Be ambitious\n\nDifferent text.\n"})
	if f := AsFailure(err); f.Code != Conflict || !strings.Contains(f.Msg, "be-ambitious") {
		t.Fatalf("duplicate source err = %v", err)
	}
	// Same text from another link is a duplicate.
	_, err = a.Add(NewEntry{Source: "https://example.com/copy.md", Body: strings.TrimPrefix(strings.SplitN(body, "---\n", 3)[2], "\n")})
	if f := AsFailure(err); f.Code != Conflict || !strings.Contains(f.Msg, "same text") {
		t.Fatalf("duplicate text err = %v", err)
	}
	// Same title and inferred author is a duplicate.
	_, err = a.Add(NewEntry{Title: "Be ambitious", Source: "https://github.com/DannyMac180/skills/blob/HEAD/other/SKILL.md", Body: "Other body."})
	if f := AsFailure(err); f.Code != Conflict {
		t.Fatalf("duplicate title err = %v", err)
	}
	if entries := a.Lib.Entries(); len(entries) != 1 {
		t.Fatalf("library has %d entries, want 1", len(entries))
	}
}

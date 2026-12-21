package app

import (
	"os"
	"path/filepath"
	"testing"
)

// My library: an installed entry plus a skill someone put in the folder by hand. The hand-made
// one is listed as only on this machine; removing the installed one leaves it alone; a stale
// copy is reported and left as it is.
func TestMineInstalledAndLocal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("BB_DATA_DIR", "")
	t.Setenv("MYSTERION_BB_SKILLS", "")
	t.Setenv("MYSTERION_LIBRARY", "")
	a, err := Open("", false)
	if err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(home, ".claude", "skills")
	hand := filepath.Join(skills, "my-own")
	if err := os.MkdirAll(hand, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(hand, "SKILL.md"), []byte("---\nname: my-own\ndescription: Mine.\n---\n\nDo the thing.\n"), 0o644)
	os.MkdirAll(filepath.Join(skills, "not-a-skill"), 0o755) // no SKILL.md: not listed

	if _, err := a.Install("matt-grilling", ""); err != nil {
		t.Fatal(err)
	}
	m, err := a.Mine(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Installed) != 1 || m.Installed[0].ID != "matt-grilling" {
		t.Fatalf("installed %v", m.Installed)
	}
	if len(m.Local) != 1 || m.Local[0].Name != "my-own" || m.Local[0].Title != "My own" || m.Local[0].Summary != "Mine." || m.Local[0].Body != "Do the thing." {
		t.Fatalf("local %+v", m.Local)
	}
	if s, err := a.Local("my-own"); err != nil || s.Path != hand {
		t.Fatalf("Local: %+v %v", s, err)
	}

	// The library's text changes after install: reported, the copy untouched.
	e, _ := a.Get("matt-grilling")
	if a.Stale(e) {
		t.Fatal("fresh install reported stale")
	}
	savedDir := filepath.Join(home, "data", "mysterion", "skills")
	before, _ := os.ReadFile(filepath.Join(savedDir, "matt-grilling", "SKILL.md"))
	e.Body += "\nOne more line.\n"
	if !a.Stale(e) {
		t.Fatal("changed text not reported")
	}
	after, _ := os.ReadFile(filepath.Join(savedDir, "matt-grilling", "SKILL.md"))
	if string(before) != string(after) {
		t.Fatal("installed copy changed on its own")
	}

	// The installed copy is linked into BB and removed with it.
	bbLink := filepath.Join(home, ".bb", "skills", "matt-grilling")
	if target, err := os.Readlink(bbLink); err != nil || target != filepath.Join(savedDir, "matt-grilling") {
		t.Fatalf("BB link = %q, %v", target, err)
	}
	if _, err := a.Remove("matt-grilling"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(bbLink); !os.IsNotExist(err) {
		t.Fatalf("BB link left behind: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hand, "SKILL.md")); err != nil {
		t.Fatal("remove touched a skill Mysterion did not install")
	}
	if m, _ := a.Mine(false); len(m.Installed) != 0 || len(m.Local) != 1 {
		t.Fatalf("after remove %+v", m)
	}
	// Remove refuses the hand-made one: it was never installed.
	if _, err := a.Remove("my-own"); AsFailure(err).Code != NotFound {
		t.Fatalf("remove my-own: %v", err)
	}
}

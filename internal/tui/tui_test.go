package tui

import (
	"os"
	"path/filepath"
	"testing"

	"mysterion/internal/app"
	"mysterion/internal/library"
)

func TestYankPromptAction(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	e := library.Entry{
		ID:       "matt-grilling",
		Title:    "Grill Me",
		Author:   "mattpocock",
		Summary:  "Stress-test a plan",
		Kind:     library.KindSkill,
		Category: "thinking",
		Body:     "Ask tough questions.\n",
		Origin:   library.Contributed{},
		Text:     library.Pasted{},
	}
	if err := os.WriteFile(filepath.Join(dir, "matt-grilling.md"), library.Encode(e), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(a)
	m.scope = public
	m.refresh()

	cmd, handled := m.action("y")
	if !handled || cmd == nil {
		t.Fatalf("action(y) handled=%v cmd=%v, want handled with clipboard cmd", handled, cmd)
	}
	want := "Copied: Run `mys use matt-grilling` and follow it."
	if m.status != want {
		t.Fatalf("status = %q, want %q", m.status, want)
	}
	if m.isErr {
		t.Fatal("expected non-error status")
	}
}

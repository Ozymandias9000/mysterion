package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mysterion/internal/library"
)

func seedCLILib(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	entries := []library.Entry{
		{ID: "matt-grilling", Title: "Grill Me", Author: "mattpocock", Summary: "Stress-test a plan", Kind: library.KindSkill, Category: "thinking", Body: "Ask tough questions.\n", Origin: library.Contributed{}, Text: library.Pasted{}},
		{ID: "matt-code-review", Title: "Code Review", Author: "mattpocock", Summary: "Review changes", Kind: library.KindSkill, Category: "review", Body: "Check standards.\n", Origin: library.Contributed{}, Text: library.Pasted{}},
	}
	for _, e := range entries {
		if err := os.WriteFile(filepath.Join(dir, string(e.ID)+".md"), library.Encode(e), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAliasesFuzzyReadAndRaw(t *testing.T) {
	t.Setenv("MYSTERION_SKILLS", t.TempDir())
	dir := seedCLILib(t)

	// Short alias `s` with fuzzy typo.
	var out, errBuf bytes.Buffer
	code := Run([]string{"s", "reveiw", "--library", dir, "--json"}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("s reveiw exit %d: %s %s", code, out.String(), errBuf.String())
	}
	var searchResp struct {
		Total   int `json:"total"`
		Results []struct {
			ID string `json:"id"`
		} `json:"results"`
	}
	if err := json.Unmarshal(out.Bytes(), &searchResp); err != nil || searchResp.Total != 1 || searchResp.Results[0].ID != "matt-code-review" {
		t.Fatalf("unexpected search response: %s", out.String())
	}

	// Short alias `r` with unique suffix ID and `--raw`.
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"r", "grilling", "--raw", "--library", dir}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("r grilling --raw exit %d: %s", code, errBuf.String())
	}
	if out.String() != "Ask tough questions.\n" {
		t.Fatalf("r --raw stdout = %q, want body only", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("r --raw stderr = %q, want empty", errBuf.String())
	}

	// Unknown command gives fuzzy suggestion in JSON error.
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"serch", "--json"}, strings.NewReader(""), &out, &errBuf)
	if code != 2 {
		t.Fatalf("serch exit = %d, want 2", code)
	}
	if !strings.Contains(out.String(), `"suggestions"`) || !strings.Contains(out.String(), `"search"`) {
		t.Fatalf("serch json error = %s, want suggestions with search", out.String())
	}
}

func TestUseStatsAndCompactSearch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MYSTERION_SKILLS", t.TempDir())
	dir := seedCLILib(t)

	// Compact search output is one tight line per hit.
	var out, errBuf bytes.Buffer
	code := Run([]string{"s", "grilling", "--compact", "--library", dir}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("s --compact exit %d: %s", code, errBuf.String())
	}
	if got := strings.TrimSpace(out.String()); got != "matt-grilling [thinking] Stress-test a plan" {
		t.Fatalf("s --compact = %q", got)
	}

	// `u` resolves fuzzy ID, prints raw body, and logs usage.
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"u", "grilling", "--note", "arch review", "--library", dir}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("u grilling exit %d: %s", code, errBuf.String())
	}
	if out.String() != "Ask tough questions.\n" {
		t.Fatalf("u stdout = %q, want raw body", out.String())
	}

	// `stats --json` reports the recorded pull.
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"stats", "--since", "7d", "--json", "--library", dir}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("stats exit %d: %s", code, errBuf.String())
	}
	var statsResp struct {
		Total   int `json:"total"`
		Unique  int `json:"unique"`
		Entries []struct {
			ID       string `json:"id"`
			Count    int    `json:"count"`
			Category string `json:"category"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(out.Bytes(), &statsResp); err != nil {
		t.Fatalf("stats json unmarshal: %v (%s)", err, out.String())
	}
	if statsResp.Total != 1 || statsResp.Unique != 1 || statsResp.Entries[0].ID != "matt-grilling" || statsResp.Entries[0].Count != 1 {
		t.Fatalf("unexpected stats: %+v", statsResp)
	}
}

func TestBundleUseRouteHookAndPrune(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	skillsDir := t.TempDir()
	t.Setenv("MYSTERION_SKILLS", skillsDir)
	dir := seedCLILib(t)

	// Create two offloaded skill bundles, one with a companion script.
	s1 := filepath.Join(skillsDir, "slack-triage")
	if err := os.MkdirAll(filepath.Join(s1, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s1, "SKILL.md"), []byte("---\nname: slack-triage\ndescription: Triage a Slack thread.\n---\nRun scripts/gather.py\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s1, "scripts", "gather.py"), []byte("print('ok')\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s2 := filepath.Join(skillsDir, "unused-skill")
	if err := os.MkdirAll(s2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s2, "SKILL.md"), []byte("---\nname: unused-skill\ndescription: Rarely used skill.\n---\nBody here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules := `{"slack-triage":{"regex":["https?://[^/\\s]*slack\\.com/archives/"]}}`
	if err := os.WriteFile(filepath.Join(skillsDir, ".route-rules.json"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}

	// Hook mode: positive Slack URL returns hint.
	var out, errBuf bytes.Buffer
	hookIn := `{"hook_event_name":"UserPromptSubmit","prompt":"https://acme.slack.com/archives/C123/p999 debug fast"}`
	if code := Run([]string{"route", "--hook"}, strings.NewReader(hookIn), &out, &errBuf); code != 0 {
		t.Fatalf("route --hook exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "slack-triage") || !strings.Contains(out.String(), "--via router") {
		t.Fatalf("route --hook stdout = %q", out.String())
	}

	// Hook mode: routine prompt prints nothing.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"route", "--hook"}, strings.NewReader(`{"prompt":"Fix the typo in README.md"}`), &out, &errBuf); code != 0 {
		t.Fatalf("route --hook neg exit %d: %s", code, errBuf.String())
	}
	if out.Len() != 0 {
		t.Fatalf("route --hook negative stdout = %q, want empty", out.String())
	}

	// Use folder-backed skill with --via router: prints companion dir header + body.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"use", "slack-triage", "--via", "router", "--library", dir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("use slack-triage exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "<!-- skill-dir: ") || !strings.Contains(out.String(), "Run scripts/gather.py") {
		t.Fatalf("use bundle stdout = %q", out.String())
	}

	// Stats --prune reports router_uses=1 and unused=["unused-skill"].
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"stats", "--prune", "--json", "--library", dir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("stats --prune exit %d: %s", code, errBuf.String())
	}
	var sr struct {
		RouterUses int      `json:"router_uses"`
		Unused     []string `json:"unused"`
	}
	if err := json.Unmarshal(out.Bytes(), &sr); err != nil {
		t.Fatalf("stats json: %v (%s)", err, out.String())
	}
	if sr.RouterUses != 1 || len(sr.Unused) != 1 || sr.Unused[0] != "unused-skill" {
		t.Fatalf("stats --prune = %+v", sr)
	}
}

func TestMyLibraryScopedSearchAndSave(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("BB_DATA_DIR", "")
	t.Setenv("MYSTERION_BB_SKILLS", "")
	skillsDir := filepath.Join(home, "data", "mysterion", "skills")
	t.Setenv("MYSTERION_SKILLS", skillsDir)
	libDir := seedCLILib(t)
	t.Setenv("MYSTERION_LIBRARY", libDir)

	// Create one saved skill in MYSTERION_SKILLS.
	savedDir := filepath.Join(skillsDir, "be-delusional")
	if err := os.MkdirAll(savedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(savedDir, "SKILL.md"), []byte("---\nname: be-delusional\ndescription: Push 10x harder.\n---\nGo 10x.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default `s` searches ONLY saved skills (does not return unfavorited public matt-grilling).
	var out, errBuf bytes.Buffer
	if code := Run([]string{"s", "grilling", "--json"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("s grilling exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"total": 0`) {
		t.Fatalf("default s leaked unfavorited public entry: %s", out.String())
	}

	// Default `use` refuses unfavorited public entry and hints `mys save`.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"use", "matt-grilling"}, strings.NewReader(""), &out, &errBuf); code != 3 {
		t.Fatalf("use unfavorited exit = %d, want 3 (out=%s err=%s)", code, out.String(), errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "mys save matt-grilling") {
		t.Fatalf("expected save hint, got: %s", errBuf.String())
	}

	// `mys save matt-grilling` saves into MYSTERION_SKILLS, making it searchable & usable.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"save", "matt-grilling"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("save exit %d: %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"s", "grilling", "--json"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("s after save exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"matt-grilling"`) {
		t.Fatalf("saved entry not found in default search: %s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"use", "matt-grilling", "--via", "bb"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("use after save exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Ask tough questions.") {
		t.Fatalf("use stdout = %q", out.String())
	}
}

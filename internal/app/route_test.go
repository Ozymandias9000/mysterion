package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"mysterion/internal/library"
)

type routeEvalSuite struct {
	Bundles []struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Summary string `json:"summary"`
	} `json:"bundles"`
	Rules    map[string]RouteRule `json:"rules"`
	Positive []struct {
		Prompt string `json:"prompt"`
		Expect string `json:"expect"`
	} `json:"positive"`
	Negative []string `json:"negative"`
}

func TestRouteEval(t *testing.T) {
	// Load self-contained eval suite from repo root test/route_eval.json.
	evalPath := filepath.Join("..", "..", "test", "route_eval.json")
	raw, err := os.ReadFile(evalPath)
	if err != nil {
		t.Fatalf("read eval suite: %v", err)
	}
	var suite routeEvalSuite
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatalf("parse eval suite: %v", err)
	}
	bundles := make([]Bundle, 0, len(suite.Bundles))
	for _, b := range suite.Bundles {
		bundles = append(bundles, Bundle{ID: library.ID(b.ID), Title: b.Title, Summary: b.Summary})
	}
	rules := suite.Rules

	var latencies []time.Duration
	hits := 0
	var misses []string
	for _, tc := range suite.Positive {
		t0 := time.Now()
		got := RouteBundles(tc.Prompt, bundles, rules, 2, 260)
		latencies = append(latencies, time.Since(t0))
		matched := false
		for _, m := range got {
			if m.ID == tc.Expect {
				matched = true
				break
			}
		}
		if matched {
			hits++
		} else {
			misses = append(misses, tc.Expect+" <- "+tc.Prompt)
		}
	}

	fps := 0
	var fpList []string
	for _, neg := range suite.Negative {
		t0 := time.Now()
		got := RouteBundles(neg, bundles, rules, 2, 260)
		latencies = append(latencies, time.Since(t0))
		if len(got) > 0 {
			fps++
			fpList = append(fpList, got[0].ID+"("+got[0].Reason+") <- "+neg)
		}
	}

	slices.Sort(latencies)
	p95 := latencies[int(float64(len(latencies))*0.95)]
	recall := float64(hits) / float64(len(suite.Positive)) * 100
	fpRate := float64(fps) / float64(len(suite.Negative)) * 100

	t.Logf("Route eval: positive=%d/%d (%.1f%% recall), negative_fp=%d/%d (%.1f%% FP), p95=%s",
		hits, len(suite.Positive), recall, fps, len(suite.Negative), fpRate, p95)
	for _, m := range misses {
		t.Logf("  MISS: %s", m)
	}
	for _, f := range fpList {
		t.Logf("  FP:   %s", f)
	}

	if recall < 95.0 {
		t.Errorf("recall %.1f%% < 95.0%%", recall)
	}
	if fpRate > 5.0 {
		t.Errorf("false positive rate %.1f%% > 5.0%%", fpRate)
	}
	if p95 > 15*time.Millisecond {
		t.Errorf("p95 latency %s > 15ms", p95)
	}
}

func TestBundlesAndRouteUnit(t *testing.T) {
	skillsDir := t.TempDir()
	// Create a multi-file skill bundle.
	skDir := filepath.Join(skillsDir, "ui-verify")
	if err := os.MkdirAll(filepath.Join(skDir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	skillMD := "---\nname: ui-verify\ndescription: Verify a web app in a real browser and record a journey video.\n---\nRun scripts/check.sh\n"
	if err := os.WriteFile(filepath.Join(skDir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skDir, "scripts", "check.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rules := map[string]RouteRule{
		"ui-verify": {Phrases: []string{"verify ui", "journey video"}},
	}
	rulesData, _ := json.Marshal(rules)
	if err := os.WriteFile(filepath.Join(skillsDir, ".route-rules.json"), rulesData, 0o644); err != nil {
		t.Fatal(err)
	}

	bundles, err := LoadBundles(skillsDir)
	if err != nil || len(bundles) != 1 {
		t.Fatalf("LoadBundles = %v, %v", bundles, err)
	}
	if len(bundles[0].Files) != 1 || bundles[0].Files[0] != "scripts/check.sh" {
		t.Fatalf("companion files = %v, want [scripts/check.sh]", bundles[0].Files)
	}

	got, err := Route("Please verify UI and record a journey video", RouteOptions{SkillsDir: skillsDir})
	if err != nil || len(got) != 1 || got[0].ID != "ui-verify" {
		t.Fatalf("Route positive = %+v, %v", got, err)
	}
	neg, err := Route("Fix the typo in README.md", RouteOptions{SkillsDir: skillsDir})
	if err != nil || len(neg) != 0 {
		t.Fatalf("Route negative = %+v, %v", neg, err)
	}
}

func TestBundleCacheInvalidatesOnSymlinkedSkillEdit(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srcRoot := t.TempDir()
	skillSrc := filepath.Join(srcRoot, "git-pr-push")
	if err := os.MkdirAll(skillSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(skillSrc, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("---\nname: git-pr-push\ndescription: Old CLI summary\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillsDir := t.TempDir()
	if err := os.Symlink(skillSrc, filepath.Join(skillsDir, "git-pr-push")); err != nil {
		t.Fatal(err)
	}

	b1, err := LoadBundles(skillsDir)
	if err != nil || len(b1) != 1 || b1[0].Summary != "Old CLI summary" {
		t.Fatalf("first load = %+v, %v", b1, err)
	}
	// Edit SKILL.md through the symlink target without touching skillsDir's mtime.
	if err := os.WriteFile(skillPath, []byte("---\nname: git-pr-push\ndescription: New CLI summary\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(skillPath, future, future)

	b2, err := LoadBundles(skillsDir)
	if err != nil || len(b2) != 1 || b2[0].Summary != "New CLI summary" {
		t.Fatalf("second load after edit = %+v, %v (want New CLI summary)", b2, err)
	}
}

func TestRouteSkipsMachineWakesAndFuzzyMatchesExplicit(t *testing.T) {
	bundles := []Bundle{
		{ID: "be-delusional", Title: "Be delusional", Summary: "Push a task 10x harder."},
		{ID: "wwltd", Title: "Wwltd", Summary: "What would Linus Torvalds do."},
		{ID: "bb-cli", Title: "Bb cli", Summary: "Use bb CLI."},
	}
	rules := map[string]RouteRule{
		"be-delusional": {Slash: []string{"be-delusional"}, Phrases: []string{"be delusional"}},
		"wwltd":         {Slash: []string{"wwltd"}, Phrases: []string{"what would linus"}},
		"bb-cli":        {Phrases: []string{"bb cli"}},
	}

	// Machine wakes must be skipped when SkipMachineWakes is true.
	for _, wake := range []string{
		"[bb system] @thread:thr_123 completed: bb cli update",
		"[bb message from thread:thr_123] please run bb cli",
		"[supervisor] PR conflict on main",
		"bb check abc123 failed (exit 1)",
	} {
		if !isMachineWake(wake) {
			t.Errorf("isMachineWake(%q) = false, want true", wake)
		}
	}

	// Fuzzy explicit slash typo and mys <id> must match.
	m1 := RouteBundles("bb is so slow. mys /be-lusional", bundles, rules, 2, 260)
	if len(m1) == 0 || m1[0].ID != "be-delusional" {
		t.Fatalf("fuzzy /be-lusional = %+v, want be-delusional", m1)
	}
	m2 := RouteBundles("mys wwltd", bundles, rules, 2, 260)
	if len(m2) == 0 || m2[0].ID != "wwltd" {
		t.Fatalf("mys wwltd = %+v, want wwltd", m2)
	}
}

func TestSearchBundlesPrefersWordBoundaryOverMidWord(t *testing.T) {
	skillsDir := t.TempDir()
	t.Setenv("MYSTERION_SKILLS", skillsDir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mk := func(id, desc string) {
		d := filepath.Join(skillsDir, id)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("---\nname: "+id+"\ndescription: "+desc+"\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("principle-build-the-lever", "Build the tool that does it.")
	mk("hors-texte", "Philosophy inquiry.")
	mk("refactoring-ui", "Design and improve user interfaces.")
	mk("impeccable", "Improve a frontend UI and design system.")

	var a App
	got := a.SearchBundles("ui")
	if len(got) < 2 {
		t.Fatalf("SearchBundles(ui) = %+v", got)
	}
	if got[0].ID != "refactoring-ui" || got[1].ID != "impeccable" {
		t.Fatalf("SearchBundles(ui) order = [%s, %s, ...], want [refactoring-ui, impeccable, ...]", got[0].ID, got[1].ID)
	}
}

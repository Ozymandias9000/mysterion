package library

import (
	"strings"
	"testing"
)

const seedFile = `---
title: "Systematic debugging: find the root cause"
author: obra
summary: Four phases
kind: skill
category: debugging
source: https://github.com/obra/superpowers/blob/HEAD/skills/systematic-debugging/SKILL.md
text_hash: sha256:0b0a0e2d3c5b1f7e9a8d6c4b2a0f1e3d5c7b9a8f6e4d2c0b1a3f5e7d9c8b6a40
read_at: 2026-12-11T17:00:00Z
license: MIT
license_file: licenses/obra__superpowers.txt
engagement_count: 1234
engagement_metric: GitHub stars
engagement_url: https://github.com/obra/superpowers
engagement_date: 2026-12-11
---

Body text
`

func TestDecodeSeedRoundTrip(t *testing.T) {
	e, err := Decode("systematic-debugging", "x.md", []byte(seedFile))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := e.Origin.(Seed)
	if !ok || s.Engagement.Count != 1234 || e.Title != "Systematic debugging: find the root cause" {
		t.Fatalf("bad decode: %+v", e)
	}
	if _, ok := s.License.(Copied); !ok {
		t.Fatal("license should be Copied")
	}
	if f, ok := e.Text.(Followed); !ok || f.ReadAt.Year() != 2026 {
		t.Fatalf("text should be Followed: %+v", e.Text)
	}
	again, err := Decode(e.ID, "x.md", Encode(e))
	if err != nil {
		t.Fatal(err)
	}
	if Encode(again) == nil || string(Encode(again)) != string(Encode(e)) {
		t.Fatal("round trip changed the file")
	}
}

func TestDecodeRefusals(t *testing.T) {
	cases := map[string]string{
		"link-only with body":         strings.Replace(seedFile, "license: MIT\nlicense_file: licenses/obra__superpowers.txt", "license: link-only", 1),
		"seed without license":        strings.Replace(seedFile, "license: MIT\n", "", 1),
		"copied without licence text": strings.Replace(seedFile, "license_file: licenses/obra__superpowers.txt\n", "", 1),
		"bad category":                strings.Replace(seedFile, "category: debugging", "category: cooking", 1),
		"seed without date":           strings.Replace(seedFile, "engagement_date: 2026-12-11\n", "", 1),
		"unknown key":                 strings.Replace(seedFile, "kind: skill", "kind: skill\nstars: 5", 1),
		"no front matter":             "hello",
		"seed not followed":           strings.Replace(seedFile, "read_at: 2026-12-11T17:00:00Z\n", "", 1),
		"bad hash":                    strings.Replace(seedFile, "sha256:0b", "md5:0b", 1),
		"http source":                 strings.Replace(seedFile, "source: https:", "source: http:", 1),
		"hash without source":         "---\ntitle: T\nauthor: a\nsummary: S\nkind: prompt\ncategory: coding\ntext_hash: sha256:" + strings.Repeat("a", 64) + "\nread_at: 2026-12-11T17:00:00Z\n---\n\nx\n",
		"contributed empty":           "---\ntitle: T\nsummary: S\nkind: prompt\ncategory: coding\n---\n",
	}
	for name, src := range cases {
		if _, err := Decode("x", "x.md", []byte(src)); err == nil {
			t.Errorf("%s: expected a refusal", name)
		}
	}
}

func TestLinkOnly(t *testing.T) {
	src := strings.Replace(seedFile, "license: MIT\nlicense_file: licenses/obra__superpowers.txt", "license: link-only", 1)
	src = strings.Replace(src, "\nBody text\n", "", 1)
	src = strings.Replace(src, "text_hash: sha256:0b0a0e2d3c5b1f7e9a8d6c4b2a0f1e3d5c7b9a8f6e4d2c0b1a3f5e7d9c8b6a40\nread_at: 2026-12-11T17:00:00Z\n", "", 1)
	e, err := Decode("x", "x.md", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if !e.IsLinkOnly() || e.Body != "" {
		t.Fatal("expected link-only with no body")
	}
}

func TestPastedWithCreditLink(t *testing.T) {
	src := "---\ntitle: T\nauthor: a\nsummary: S\nkind: prompt\ncategory: coding\nsource: https://example.com/x\n---\n\nhello\n"
	e, err := Decode("t", "t.md", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Text.(Pasted); !ok || e.Source == "" {
		t.Fatalf("want pasted with a credit link: %+v", e)
	}
}

func TestTextHashIgnoresSurroundingBlankLines(t *testing.T) {
	if TextHash("\nabc\n\n") != TextHash("abc") {
		t.Fatal("hash should ignore surrounding newlines")
	}
}

func TestRankAndSearch(t *testing.T) {
	a := Entry{ID: "a", Title: "Alpha", Summary: "s", Category: "coding", Origin: Contributed{}, Body: "zebra"}
	b := Entry{ID: "b", Title: "Beta zebra", Summary: "s", Category: "review", Origin: Seed{Engagement: Engagement{Count: 10}}, Body: "x"}
	lib := &Library{loaded: true, opt: LoadOptions{ForSearch: true}}
	lib.reset(2)
	for _, e := range []Entry{a, b} {
		lib.add(flatten(string(e.ID)+".md", fileKey{}, e), wordsOf(e))
	}
	r := Rank(lib.Entries(), Counts{"a": 1})
	if r[0].ID != "a" {
		t.Fatal("votes should rank first")
	}
	got := lib.Search(Filter{Query: "zebra"}, Counts{"a": 1})
	if len(got) != 2 || got[0].ID != "b" {
		t.Fatalf("title hit should beat body hit: %v", got)
	}
	if got := lib.Search(Filter{Category: "review"}, nil); len(got) != 1 {
		t.Fatal("category filter")
	}
}

func TestSlugify(t *testing.T) {
	if got := Slugify("  Hello, World! v2 "); got != "hello-world-v2" {
		t.Fatal(got)
	}
}

func TestReadingBodyDropsRepeatedTitle(t *testing.T) {
	e := Entry{Title: "Code review", Body: "\n# Code Review\n\nText\n"}
	if got := e.ReadingBody(); got != "Text\n" {
		t.Fatalf("got %q", got)
	}
	e.Body = "# IDENTITY and PURPOSE\n\nText\n"
	if got := e.ReadingBody(); got != e.Body {
		t.Fatalf("kept heading changed: %q", got)
	}
}

func TestContainsLower(t *testing.T) {
	for _, c := range []struct {
		s, w string
		want bool
	}{{"Code Review", "review", true}, {"Code Review", "code r", true}, {"Code", "codes", false}, {"", "", true}, {"Ünïcode Straße", "straße", true}, {"ABC", "abd", false}} {
		if got := containsLower(c.s, c.w); got != c.want {
			t.Errorf("containsLower(%q, %q) = %v", c.s, c.w, got)
		}
	}
}

package source

import "testing"

func TestCanonical(t *testing.T) {
	want := Canonical("https://github.com/DannyMac180/skills/blob/HEAD/move-37/SKILL.md")
	for _, link := range []string{
		"https://github.com/DannyMac180/skills/blob/main/move-37/SKILL.md",
		"https://github.com/DannyMac180/skills/blob/d31bdc9679ff2e51677981c2d6781cf53669a4f0/move-37/SKILL.md?raw=1#top",
		"https://raw.githubusercontent.com/DannyMac180/skills/HEAD/move-37/SKILL.md",
	} {
		if got := Canonical(link); got != want {
			t.Errorf("Canonical(%q) = %q, want %q", link, got, want)
		}
	}
	if Canonical("https://github.com/DannyMac180/skills/blob/HEAD/other/SKILL.md") == want {
		t.Fatal("different files canonicalized equal")
	}
}

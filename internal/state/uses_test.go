package state

import (
	"testing"
	"time"
)

func TestRecordReadAndSummarizeUses(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	if _, err := RecordUse("matt-grilling", "/repo/a", "plan review", "router"); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordUse("matt-code-review", "/repo/b", "", "manual"); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordUse("matt-grilling", "/repo/c", "", ""); err != nil {
		t.Fatal(err)
	}

	s, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Tried["matt-grilling"]; !ok {
		t.Fatal("RecordUse did not mark entry tried in state.json")
	}

	all, err := ReadUses(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("ReadUses len = %d, want 3", len(all))
	}

	sum := SummarizeUses(all)
	if len(sum) != 2 || sum[0].ID != "matt-grilling" || sum[0].Count != 2 || sum[0].RouterCount != 1 || sum[0].ManualCount != 1 || sum[0].LastCWD != "/repo/c" {
		t.Fatalf("SummarizeUses = %+v", sum)
	}

	future, err := ReadUses(time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(future) != 0 {
		t.Fatalf("ReadUses(future) len = %d, want 0", len(future))
	}
}

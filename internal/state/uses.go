package state

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"mysterion/internal/library"
)

// UseEvent is one recorded pull of a skill or prompt via `mysterion use`.
type UseEvent struct {
	ID   library.ID `json:"id"`
	At   time.Time  `json:"at"`
	CWD  string     `json:"cwd,omitempty"`
	Note string     `json:"note,omitempty"`
	Via  string     `json:"via,omitempty"` // "router", "bb", or "manual"
}

// UseSummary aggregates UseEvents for one entry.
type UseSummary struct {
	ID          library.ID `json:"id"`
	Count       int        `json:"count"`
	RouterCount int        `json:"router_count,omitempty"`
	BBCount     int        `json:"bb_count,omitempty"`
	ManualCount int        `json:"manual_count,omitempty"`
	FirstAt     time.Time  `json:"first_at"`
	LastAt      time.Time  `json:"last_at"`
	LastCWD     string     `json:"last_cwd,omitempty"`
}

func usesPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "uses.jsonl"), nil
}

// RecordUse appends one UseEvent to uses.jsonl and marks the entry tried in state.json
// under the shared state lock.
func RecordUse(id library.ID, cwd, note, via string) (UseEvent, error) {
	if via == "" {
		via = "manual"
	}
	ev := UseEvent{
		ID:   id,
		At:   time.Now().UTC(),
		CWD:  cwd,
		Note: note,
		Via:  via,
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return UseEvent{}, err
	}
	line = append(line, '\n')

	err = Update(func(s *State) error {
		up, err := usesPath()
		if err != nil {
			return err
		}
		f, err := os.OpenFile(up, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		if _, err := f.Write(line); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		if _, ok := s.Tried[id]; !ok {
			s.Tried[id] = ev.At
		}
		return nil
	})
	if err != nil {
		return UseEvent{}, err
	}
	return ev, nil
}

// ReadUses reads recorded use events, optionally filtering to events at or after since.
func ReadUses(since time.Time) ([]UseEvent, error) {
	up, err := usesPath()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(up)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []UseEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 1<<20)
	for sc.Scan() {
		b := sc.Bytes()
		if len(b) == 0 {
			continue
		}
		var ev UseEvent
		if err := json.Unmarshal(b, &ev); err != nil {
			continue // ignore malformed trailing line
		}
		if !since.IsZero() && ev.At.Before(since) {
			continue
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// SummarizeUses groups events by entry ID, sorted by count desc, then last_at desc, then ID.
func SummarizeUses(events []UseEvent) []UseSummary {
	byID := make(map[library.ID]*UseSummary)
	for _, ev := range events {
		s, ok := byID[ev.ID]
		if !ok {
			s = &UseSummary{ID: ev.ID, FirstAt: ev.At, LastAt: ev.At, LastCWD: ev.CWD}
			byID[ev.ID] = s
		}
		s.Count++
		switch ev.Via {
		case "router":
			s.RouterCount++
		case "bb":
			s.BBCount++
		default:
			s.ManualCount++
		}
		if ev.At.Before(s.FirstAt) {
			s.FirstAt = ev.At
		}
		if !ev.At.Before(s.LastAt) {
			s.LastAt = ev.At
			if ev.CWD != "" {
				s.LastCWD = ev.CWD
			}
		}
	}
	out := make([]UseSummary, 0, len(byID))
	for _, s := range byID {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b UseSummary) int {
		if a.Count != b.Count {
			return cmp.Compare(b.Count, a.Count)
		}
		if !a.LastAt.Equal(b.LastAt) {
			if b.LastAt.After(a.LastAt) {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

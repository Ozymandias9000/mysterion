// Package state holds what this user has done on this machine: tried, installed, voted,
// and the last fetched public vote counts. One JSON file, written atomically under a lock.
package state

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"mysterion/internal/library"
)

type Install struct {
	Path        string    `json:"path"`                   // the <dir>/<id> folder mysterion wrote
	CreatedRoot string    `json:"created_root,omitempty"` // highest folder mysterion created; remove deletes up to it when empty
	At          time.Time `json:"at"`
	Hash        string    `json:"text_hash,omitempty"` // the text the copy was made from; the copy never changes on its own
}

type State struct {
	Tried     map[library.ID]time.Time `json:"tried"`
	Installed map[library.ID]Install   `json:"installed"`
	Voted     map[library.ID]time.Time `json:"voted"`
	View      string                   `json:"view,omitempty"` // the terminal UI's last library: mine or public
	Counts    library.Counts           `json:"counts"`
	CountsAt  time.Time                `json:"counts_at,omitzero"`
}

func empty() *State {
	return &State{Tried: map[library.ID]time.Time{}, Installed: map[library.ID]Install{}, Voted: map[library.ID]time.Time{}, Counts: library.Counts{}}
}

// Dir is $XDG_STATE_HOME/mysterion or ~/.local/state/mysterion.
func Dir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "mysterion"), nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".local", "state", "mysterion"), nil
}

func path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "state.json"), nil
}

// Read loads the state; a missing file is the empty state.
func Read() (*State, error) {
	p, err := path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return empty(), nil
	}
	if err != nil {
		return nil, err
	}
	s := empty()
	if err := json.Unmarshal(data, s); err != nil {
		return nil, errors.New("state file " + p + " is not valid JSON: " + err.Error())
	}
	if s.Tried == nil {
		s.Tried = map[library.ID]time.Time{}
	}
	if s.Installed == nil {
		s.Installed = map[library.ID]Install{}
	}
	if s.Voted == nil {
		s.Voted = map[library.ID]time.Time{}
	}
	if s.Counts == nil {
		s.Counts = library.Counts{}
	}
	return s, nil
}

// Update reads, applies fn and writes back while holding an exclusive lock, so two
// mysterion processes never lose each other's changes. If fn fails nothing is written.
func Update(fn func(*State) error) error {
	d, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(filepath.Join(d, "lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := lock(lf); err != nil {
		return err
	}
	defer unlock(lf)
	s, err := Read()
	if err != nil {
		return err
	}
	if err := fn(s); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(d, ".state-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	p, _ := path()
	return os.Rename(tmp.Name(), p)
}

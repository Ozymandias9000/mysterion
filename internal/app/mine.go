package app

import (
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mysterion/internal/install"
	"mysterion/internal/library"
	"mysterion/internal/remote"
	"mysterion/internal/source"
	"mysterion/internal/state"
)

// LocalSkill is a skill found in an agent skills folder that Mysterion did not install. It is
// only shown, read and (with the person's word) submitted: never voted on or removed, because
// Mysterion does not delete files it did not put there.
type LocalSkill struct {
	Name    string `json:"id"`   // its folder name
	Path    string `json:"path"` // the folder
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Body    string `json:"body,omitempty"`
}

// Mine is this machine's library: entries installed from the library (ranked) and skills only
// on this machine (by name). It needs no network.
type Mine struct {
	Installed []library.Entry
	Local     []LocalSkill
	Rank      map[library.ID]int // each installed entry's place in the public ranking
}

func (m Mine) Len() int { return len(m.Installed) + len(m.Local) }

// SkillDirs are the folders searched for skills: Mysterion's saved/offloaded skills folder,
// ~/.claude/skills, and every folder Mysterion installed into.
func (a *App) SkillDirs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if d, err := BundlesDir(); err == nil {
		add(d)
	}
	if d, err := install.DefaultDir(); err == nil {
		add(d)
	}
	if h, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(h, ".claude", "skills"))
	}
	ids := make([]string, 0, len(a.State.Installed))
	for id := range a.State.Installed {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	for _, id := range ids {
		add(filepath.Dir(a.State.Installed[library.ID(id)].Path))
	}
	return out
}

// Mine lists what is on this machine.
func (a *App) Mine(withBodies bool) (Mine, error) {
	var m Mine
	ours := map[string]bool{}
	m.Rank = map[library.ID]int{}
	for i, id := range a.Lib.RankedIDs(a.State.Counts) {
		if in, ok := a.State.Installed[id]; ok {
			e, found := a.Lib.Get(id)
			if !found {
				continue
			}
			e.Body = "" // listed, not read
			m.Installed = append(m.Installed, e)
			m.Rank[id] = i + 1
			ours[in.Path] = true
		}
	}
	seenLocal := map[string]bool{}
	for _, dir := range a.SkillDirs() {
		items, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return m, err
		}
		for _, it := range items {
			name := it.Name()
			p := filepath.Join(dir, name)
			if ours[p] || strings.HasPrefix(name, ".") || seenLocal[name] {
				continue
			}
			s, ok := readLocal(p, withBodies)
			if ok {
				seenLocal[name] = true
				m.Local = append(m.Local, s)
			}
		}
	}
	sort.Slice(m.Local, func(i, j int) bool { return m.Local[i].Name < m.Local[j].Name })
	return m, nil
}

// readLocal reads <folder>/SKILL.md; false when there is none, or when the folder is one
// Mysterion wrote (it belongs to an install, even if this state file forgot it).
func readLocal(folder string, withBody bool) (LocalSkill, bool) {
	data, err := os.ReadFile(filepath.Join(folder, "SKILL.md"))
	if err != nil || install.Wrote(data) {
		return LocalSkill{}, false
	}
	name := filepath.Base(folder)
	s := LocalSkill{Name: name, Path: folder, Title: humanize(name)}
	if r, err := source.Parse(string(data), time.Time{}); err == nil {
		if r.Name != "" {
			s.Title = humanize(r.Name)
		}
		s.Summary = r.Description
		if withBody {
			s.Body = r.Body
		}
	}
	return s, true
}

// Local finds one skill only on this machine by its folder name.
func (a *App) Local(name string) (LocalSkill, error) {
	m, err := a.Mine(true)
	if err != nil {
		return LocalSkill{}, err
	}
	for _, s := range m.Local {
		if s.Name == name {
			return s, nil
		}
	}
	return LocalSkill{}, Fail(NotFound, "no skill %q in %s", name, strings.Join(a.SkillDirs(), " or "))
}

// Stale reports whether an installed copy was made from an older text than the library holds.
// The copy is never changed on its own; installing again takes the new text.
func (a *App) Stale(e library.Entry) bool {
	in, ok := a.State.Installed[e.ID]
	return ok && in.Hash != "" && !e.IsLinkOnly() && in.Hash != e.BodyHash()
}

// DefaultAuthor is the login name, so a local add or submit is attributed without asking.
func DefaultAuthor() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// Submit sends a skill only on this machine to the public library's review queue, on the
// person's word. Nothing on this machine changes.
func (a *App) Submit(name, category, author string) (string, error) {
	s, err := a.Local(name)
	if err != nil {
		return "", err
	}
	c, ok := library.ParseCategory(category)
	if !ok {
		return "", Fail(Usage, "pick a category with --category: %s", strings.Join(library.CategoryIDs(), ", "))
	}
	if strings.TrimSpace(author) == "" {
		return "", Fail(Usage, "pass --author")
	}
	summary := s.Summary
	if summary == "" {
		summary = firstLine(s.Body)
	}
	if len(summary) > 280 {
		summary = summary[:277] + "..."
	}
	r, err := remote.New()
	if err != nil {
		return "", err
	}
	return r.Submit(remote.Submission{Title: s.Title, Author: author, Summary: summary, Kind: "skill", Category: string(c), Body: s.Body})
}

// SetView remembers which library the terminal UI showed last, so it opens there next time.
func (a *App) SetView(v string) error {
	return state.Update(func(s *state.State) error {
		s.View = v
		a.State = s
		return nil
	})
}

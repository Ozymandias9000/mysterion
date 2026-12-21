// Package app is every Mysterion job, shared by the CLI and the terminal UI.
// Each job returns a value or a *Failure carrying the documented exit code.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"mysterion/internal/install"
	"mysterion/internal/library"
	"mysterion/internal/remote"
	"mysterion/internal/source"
	"mysterion/internal/state"
)

// Code is a stable, documented process exit code.
type Code int

const (
	OK          Code = 0
	Internal    Code = 1
	Usage       Code = 2
	NotFound    Code = 3
	Conflict    Code = 4
	Network     Code = 5
	Refused     Code = 6
	NothingLeft Code = 7
)

var codeNames = map[Code]string{OK: "ok", Internal: "internal", Usage: "usage", NotFound: "not_found",
	Conflict: "conflict", Network: "network", Refused: "refused", NothingLeft: "nothing_left"}

func (c Code) Name() string { return codeNames[c] }

// Failure is an expected failure with its exit code.
type Failure struct {
	Code        Code
	Msg         string
	Suggestions []string
}

func (f *Failure) Error() string { return f.Msg }

func Fail(c Code, format string, a ...any) *Failure {
	return &Failure{Code: c, Msg: fmt.Sprintf(format, a...)}
}

func FailSuggest(c Code, suggestions []string, format string, a ...any) *Failure {
	return &Failure{Code: c, Msg: fmt.Sprintf(format, a...), Suggestions: suggestions}
}

// AsFailure maps any error to a Failure: expected outcomes get their code, the rest are Internal.
func AsFailure(err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	switch {
	case errors.Is(err, remote.ErrNoAPI), errors.Is(err, remote.ErrUnreachable):
		return &Failure{Code: Network, Msg: err.Error()}
	case errors.Is(err, remote.ErrBadRequest):
		return &Failure{Code: Usage, Msg: err.Error()}
	case errors.Is(err, remote.ErrRateLimited), errors.Is(err, remote.ErrForbidden), errors.Is(err, install.ErrLinkOnly), errors.Is(err, install.ErrNeedsFiles):
		return &Failure{Code: Refused, Msg: err.Error()}
	case errors.Is(err, remote.ErrUnknown), errors.Is(err, remote.ErrNoSuch):
		return &Failure{Code: NotFound, Msg: err.Error()}
	case errors.Is(err, install.ErrNotOurs):
		return &Failure{Code: Conflict, Msg: err.Error()}
	}
	return &Failure{Code: Internal, Msg: err.Error()}
}

// LibraryDir resolves --library, then MYSTERION_LIBRARY, then $XDG_DATA_HOME/mysterion/library.
func LibraryDir(flag string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	if d := os.Getenv("MYSTERION_LIBRARY"); d != "" {
		return d, nil
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(base, "mysterion", "library"), nil
}

// App is an opened library plus this user's state.
type App struct {
	Lib   *library.Library
	State *state.State
}

// Open loads the library (seeding a default one on first use) and the user state.
func Open(libFlag string, forSearch bool) (*App, error) {
	dir, err := LibraryDir(libFlag)
	if err != nil {
		return nil, err
	}
	if libFlag == "" && os.Getenv("MYSTERION_LIBRARY") == "" {
		if err := ensureSeeded(dir); err != nil {
			return nil, err
		}
	}
	lib, err := library.Open(dir, library.LoadOptions{ForSearch: forSearch})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, Fail(NotFound, "library folder %s does not exist", dir)
	}
	if err != nil {
		return nil, err
	}
	st, err := state.Read()
	if err != nil {
		return nil, err
	}
	return &App{Lib: lib, State: st}, nil
}

func (a *App) Get(id string) (library.Entry, error) {
	pid, ok := library.ParseID(id)
	if !ok {
		return library.Entry{}, Fail(Usage, "%q is not a valid id (lowercase letters, digits and dashes)", id)
	}
	e, ok := a.Lib.Get(pid)
	if !ok {
		return library.Entry{}, a.notFoundErr(id)
	}
	return e, nil
}

// Resolve finds an entry by exact ID, or by a unique fuzzy/suffix match when unambiguous.
// It returns matched=true when the entry was resolved via fuzzy matching rather than exact ID.
func (a *App) Resolve(query string) (library.Entry, bool, error) {
	if pid, ok := library.ParseID(query); ok {
		if e, ok := a.Lib.Get(pid); ok {
			return e, false, nil
		}
	}
	matches := a.Lib.SuggestIDs(query, 5)
	if len(matches) == 1 || (len(matches) > 1 && matches[0].Score >= 850 && matches[0].Score > matches[1].Score) {
		if e, ok := a.Lib.Get(matches[0].ID); ok {
			return e, true, nil
		}
	}
	return library.Entry{}, false, a.notFoundErr(query)
}

func (a *App) notFoundErr(query string) *Failure {
	matches := a.Lib.SuggestIDs(query, 5)
	if len(matches) > 0 {
		sugs := make([]string, len(matches))
		for i, m := range matches {
			sugs[i] = string(m.ID)
		}
		return FailSuggest(NotFound, sugs, "no entry %q (did you mean: %s)", query, strings.Join(sugs, ", "))
	}
	return Fail(NotFound, "no entry %q (try: mysterion search %s)", query, strings.ReplaceAll(query, "-", " "))
}

func (a *App) Search(f library.Filter) []library.Entry { return a.Lib.Search(f, a.State.Counts) }

// SearchN keeps the best limit results (all when 0) and says how many matched.
func (a *App) SearchN(f library.Filter, limit int) ([]library.Entry, int) {
	return a.Lib.SearchN(f, a.State.Counts, limit)
}

func (a *App) Ranked() []library.Entry { return library.Rank(a.Lib.Entries(), a.State.Counts) }

// Next returns the best-ranked entry this user has not tried and marks it tried.
func (a *App) Next(cat library.Category) (library.Entry, error) {
	for _, id := range a.Lib.RankedIDs(a.State.Counts) {
		if _, tried := a.State.Tried[id]; tried {
			continue
		}
		e, ok := a.Lib.Get(id)
		if !ok || (cat != "" && e.Category != cat) {
			continue
		}
		if err := a.markTried(e.ID); err != nil {
			return library.Entry{}, err
		}
		return e, nil
	}
	return library.Entry{}, Fail(NothingLeft, "you have tried every entry%s", map[bool]string{true: " in " + string(cat), false: ""}[cat != ""])
}

func (a *App) markTried(id library.ID) error {
	return state.Update(func(s *state.State) error {
		if _, ok := s.Tried[id]; !ok {
			s.Tried[id] = time.Now().UTC()
		}
		a.State = s
		return nil
	})
}

// Use resolves a library entry, records a usage event (and marks it tried), and returns it.
func (a *App) Use(query, cwd, note, via string) (library.Entry, state.UseEvent, bool, error) {
	e, matched, err := a.Resolve(query)
	if err != nil {
		return library.Entry{}, state.UseEvent{}, false, err
	}
	ev, err := state.RecordUse(e.ID, cwd, note, via)
	if err != nil {
		return library.Entry{}, state.UseEvent{}, false, err
	}
	if st, rerr := state.Read(); rerr == nil {
		a.State = st
	}
	return e, ev, matched, nil
}

// StatsRow is one entry's aggregated usage, enriched with category/title when in the library.
type StatsRow struct {
	state.UseSummary
	Title    string `json:"title,omitempty"`
	Category string `json:"category,omitempty"`
}

// StatsResult summarizes recorded `use` pulls.
type StatsResult struct {
	Total      int              `json:"total"`
	Unique     int              `json:"unique"`
	RouterUses int              `json:"router_uses"`
	BBUses     int              `json:"bb_uses,omitempty"`
	ManualUses int              `json:"manual_uses"`
	Rows       []StatsRow       `json:"entries"`
	Recent     []state.UseEvent `json:"recent"`
	Unused     []string         `json:"unused,omitempty"`
}

// Stats returns usage counts and recent pulls at or after since (zero = all time).
// When includeUnused is true, Unused lists offloaded bundles with 0 pulls in the window.
func (a *App) Stats(since time.Time, recentLimit int, includeUnused bool) (StatsResult, error) {
	events, err := state.ReadUses(since)
	if err != nil {
		return StatsResult{}, err
	}
	sum := state.SummarizeUses(events)
	rows := make([]StatsRow, len(sum))
	usedIDs := make(map[library.ID]bool, len(sum))
	bundles, _ := a.Bundles()
	bundleByID := make(map[library.ID]Bundle, len(bundles))
	for _, b := range bundles {
		bundleByID[b.ID] = b
	}
	routerUses, bbUses, manualUses := 0, 0, 0
	for i, s := range sum {
		usedIDs[s.ID] = true
		routerUses += s.RouterCount
		bbUses += s.BBCount
		manualUses += s.ManualCount
		r := StatsRow{UseSummary: s}
		if b, ok := bundleByID[s.ID]; ok {
			r.Title = b.Title
			r.Category = "offloaded"
		} else if e, ok := a.Lib.Get(s.ID); ok {
			r.Title = e.Title
			r.Category = string(e.Category)
		}
		rows[i] = r
	}
	n := len(events)
	if recentLimit > 0 && n > recentLimit {
		n = recentLimit
	}
	recent := make([]state.UseEvent, n)
	for i := 0; i < n; i++ {
		recent[i] = events[len(events)-1-i]
	}
	var unused []string
	if includeUnused {
		for _, b := range bundles {
			if !usedIDs[b.ID] {
				unused = append(unused, string(b.ID))
			}
		}
	}
	return StatsResult{
		Total:      len(events),
		Unique:     len(rows),
		RouterUses: routerUses,
		BBUses:     bbUses,
		ManualUses: manualUses,
		Rows:       rows,
		Recent:     recent,
		Unused:     unused,
	}, nil
}

// Install copies an entry into the agent skills folder.
func (a *App) Install(id, dir string) (install.Result, error) {
	e, err := a.Get(id)
	if err != nil {
		return install.Result{}, err
	}
	return a.installEntry(e, dir)
}

func (a *App) installEntry(e library.Entry, dir string) (install.Result, error) {
	var err error
	if dir == "" {
		if dir, err = install.DefaultDir(); err != nil {
			return install.Result{}, err
		}
	}
	dir, _ = filepath.Abs(dir)
	var licText []byte
	if s, ok := e.Origin.(library.Seed); ok {
		if c, ok := s.License.(library.Copied); ok && c.File != "" {
			if licText, err = os.ReadFile(filepath.Join(a.Lib.Dir, c.File)); err != nil {
				return install.Result{}, Fail(Internal, "licence text %s is missing from the library: %v", c.File, err)
			}
		}
	}
	var res install.Result
	err = state.Update(func(s *state.State) error {
		prev, had := s.Installed[e.ID]
		r, err := install.Install(e, dir, licText)
		if err != nil {
			return err
		}
		if had && prev.Path == r.Path {
			r.CreatedRoot = prev.CreatedRoot
		}
		res = r
		if err := linkBBSkill(e.ID, r.Path); err != nil {
			return err
		}
		s.Installed[e.ID] = state.Install{Path: r.Path, CreatedRoot: r.CreatedRoot, At: time.Now().UTC(), Hash: e.BodyHash()}
		if _, ok := s.Tried[e.ID]; !ok {
			s.Tried[e.ID] = time.Now().UTC()
		}
		a.State = s
		return nil
	})
	return res, err
}

// Remove takes an installed entry back out and forgets the install.
func (a *App) Remove(id string) (string, error) {
	pid, ok := library.ParseID(id)
	if !ok {
		return "", Fail(Usage, "%q is not a valid id", id)
	}
	var path string
	err := state.Update(func(s *state.State) error {
		in, ok := s.Installed[pid]
		if !ok {
			return Fail(NotFound, "%s is not installed", id)
		}
		if err := install.Remove(pid, in.Path, in.CreatedRoot); err != nil {
			return err
		}
		if err := unlinkBBSkill(pid, in.Path); err != nil {
			return err
		}
		path = in.Path
		delete(s.Installed, pid)
		a.State = s
		return nil
	})
	return path, err
}

// Classify moves an entry to another category by rewriting its file.
func (a *App) Classify(id, cat string) (library.Entry, error) {
	e, err := a.Get(id)
	if err != nil {
		return e, err
	}
	c, ok := library.ParseCategory(cat)
	if !ok {
		return e, Fail(Usage, "category %q is not one of: %s", cat, strings.Join(library.CategoryIDs(), ", "))
	}
	e.Category = c
	if err := a.Lib.WriteEntry(e, false); err != nil {
		return e, err
	}
	return e, nil
}

// NewEntry is what a person supplies to add a prompt. With a Source and no Body the entry
// follows that link: its text is read now and kept up to date by refresh. With a Body the text
// is pasted and Source is only a credit link.
type NewEntry struct {
	ID, Title, Author, Summary, Kind, Category, Source, Body string
}

// Add validates and writes a contributed entry. Validation goes through the same decoder
// that loads files, so an added entry can always be read back. Fields left empty are inferred
// from the link and text, and an entry duplicating one already in the library is refused.
func (a *App) Add(n NewEntry) (library.Entry, error) {
	n.Source = strings.TrimSpace(n.Source)
	var text library.Text = library.Pasted{}
	var r source.Read
	var kindHint library.Kind
	if strings.TrimSpace(n.Body) == "" && n.Source != "" {
		var err error
		r, err = source.Fetch(context.Background(), n.Source, time.Now())
		if err != nil {
			return library.Entry{}, readFailure(n.Source, err)
		}
		n.Body, text = r.Body, library.Followed{Hash: r.Hash, ReadAt: r.At}
		kindHint = inferKind(n.Source, n.Body)
		if r.Name != "" || r.Description != "" {
			kindHint = library.KindSkill
		}
	} else {
		kindHint = inferKind(n.Source, n.Body)
		if strings.HasPrefix(n.Body, "---\n") {
			if p, err := source.Parse(n.Body, time.Now()); err == nil {
				n.Body, r.Name, r.Description = p.Body, p.Name, p.Description
				if p.Name != "" || p.Description != "" {
					kindHint = library.KindSkill
				}
			}
		}
	}
	n.Title = strings.TrimSpace(n.Title)
	if n.Title == "" {
		n.Title = titleOf(r.Name, n.Body, n.Source)
		if n.Title == "" {
			n.Title = firstLine(n.Body)
		}
	}
	if n.Summary == "" {
		n.Summary = r.Description
	}
	if strings.TrimSpace(n.Summary) == "" {
		n.Summary = firstLine(n.Body)
	}
	if strings.TrimSpace(n.Author) == "" {
		n.Author = inferAuthor(n.Source)
		if n.Author == "" {
			n.Author = DefaultAuthor()
		}
	}
	if n.Kind == "" {
		n.Kind = string(kindHint)
	}
	kind, ok := library.ParseKind(n.Kind)
	if !ok {
		return library.Entry{}, Fail(Usage, "kind must be prompt or skill")
	}
	if n.Category == "" {
		n.Category = string(inferCategory(n.Title, n.Summary, n.Body, kind))
	}
	id := library.ID(n.ID)
	if n.ID == "" {
		id = library.Slugify(n.Title)
	}
	if _, ok := library.ParseID(string(id)); !ok {
		return library.Entry{}, Fail(Usage, "cannot make an id from title %q; pass --id or --title", n.Title)
	}
	if dup, why := a.duplicateOf(id, n.Title, n.Author, n.Source, n.Body); dup != "" {
		return library.Entry{}, Fail(Conflict, "already in the library as %s (%s); save it with `mys save %s`", dup, why, dup)
	}
	draft := library.Entry{ID: id, Title: strings.TrimSpace(n.Title), Author: strings.TrimSpace(n.Author), Summary: strings.TrimSpace(n.Summary),
		Kind: kind, Category: library.Category(strings.ToLower(n.Category)),
		Origin: library.Contributed{}, Source: n.Source, Text: text, Body: n.Body}
	e, err := library.Decode(id, a.Lib.Path(id), library.Encode(draft))
	if err != nil {
		var de *library.DecodeError
		if errors.As(err, &de) {
			return library.Entry{}, Fail(Usage, "%s", de.Reason)
		}
		return library.Entry{}, err
	}
	if err := a.Lib.WriteEntry(e, true); errors.Is(err, fs.ErrExist) {
		return library.Entry{}, Fail(Conflict, "an entry with id %q already exists; pass --id", id)
	} else if err != nil {
		return library.Entry{}, err
	}
	if l, lerr := library.Load(a.Lib.Dir, library.LoadOptions{}); lerr == nil {
		a.Lib = l
	}
	if e.Kind == library.KindSkill {
		if _, err := a.installEntry(e, ""); err != nil {
			return library.Entry{}, err
		}
	}
	return e, nil
}

// duplicateOf finds an existing library entry with the same id, source file (ignoring the
// GitHub ref), text, or title and author.
func (a *App) duplicateOf(id library.ID, title, author, src, body string) (library.ID, string) {
	c := source.Canonical(src)
	h := library.TextHash(body)
	ta := strings.ToLower(strings.TrimSpace(title)) + "\x00" + strings.ToLower(strings.TrimSpace(author))
	for _, e := range a.Lib.Entries() {
		switch {
		case c != "" && source.Canonical(e.Source) == c:
			return e.ID, "same source"
		case e.BodyHash() == h:
			return e.ID, "same text"
		case strings.ToLower(strings.TrimSpace(e.Title))+"\x00"+strings.ToLower(strings.TrimSpace(e.Author)) == ta:
			return e.ID, "same title and author"
		case e.ID == id:
			return e.ID, "same id"
		}
	}
	return "", ""
}

func readFailure(link string, err error) error {
	switch {
	case errors.Is(err, source.ErrNotHTTPS):
		return Fail(Usage, "%s: %v", link, err)
	case errors.Is(err, source.ErrTooBig), errors.Is(err, source.ErrNotText):
		return Fail(Refused, "%s: %v", link, err)
	}
	return Fail(Network, "could not read %s: %v", link, err)
}

// titleOf names a followed text: its name field, else its first "# " heading, else the
// link's file name (the folder's for README and SKILL files).
func titleOf(name, body, link string) string {
	if t := humanize(name); t != "" {
		return t
	}
	for _, line := range strings.Split(body, "\n") {
		if t, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok && strings.TrimSpace(t) != "" {
			return strings.TrimSpace(t)
		}
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		base := strings.TrimSuffix(parts[i], path.Ext(parts[i]))
		if up := strings.ToUpper(base); up != "README" && up != "SKILL" && up != "" {
			return humanize(base)
		}
	}
	return ""
}

func humanize(name string) string {
	s := strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Refreshed is what one refresh did to an entry.
type Refreshed struct {
	ID      library.ID `json:"id"`
	Changed bool       `json:"changed"`         // the text was replaced by a newer one
	Error   string     `json:"error,omitempty"` // the read failed; the last good copy stays
}

// Refresh re-reads followed entries straight from their links (all contributed ones when ids is
// empty) and adopts any new text. Seeds and public entries get their text through Sync instead,
// where the public site's update policy applies.
func (a *App) Refresh(ids []string) ([]Refreshed, error) {
	var todo []library.Entry
	if len(ids) == 0 {
		for _, e := range a.Lib.Entries() {
			_, followed := e.Text.(library.Followed)
			_, local := e.Origin.(library.Contributed)
			if followed && local {
				if full, ok := a.Lib.Get(e.ID); ok {
					todo = append(todo, full)
				}
			}
		}
	}
	for _, id := range ids {
		e, err := a.Get(id)
		if err != nil {
			return nil, err
		}
		if _, ok := e.Text.(library.Followed); !ok {
			return nil, Fail(Refused, "%s does not follow a link (its text was pasted, or it is link-only)", id)
		}
		todo = append(todo, e)
	}
	var out []Refreshed
	for _, e := range todo {
		r, err := source.Fetch(context.Background(), e.Source, time.Now())
		next, res := Adopt(e, r, err, time.Now())
		out = append(out, res)
		if err := a.Lib.WriteEntry(next, false); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Adopt applies one read to an entry: new text replaces the old, a failed read keeps the last
// good copy and records when it failed. Pure, so it is tested without a network.
func Adopt(e library.Entry, r source.Read, readErr error, now time.Time) (library.Entry, Refreshed) {
	t, _ := e.Text.(library.Followed)
	if readErr != nil {
		t.FailedAt = now.UTC().Truncate(time.Second)
		e.Text = t
		return e, Refreshed{ID: e.ID, Error: readErr.Error()}
	}
	changed := r.Hash != t.Hash
	if !changed {
		t.FailedAt = time.Time{}
		e.Text = t // same text: keep when it was first read
		return e, Refreshed{ID: e.ID}
	}
	e.Body, e.Text = r.Body, library.Followed{Hash: r.Hash, ReadAt: r.At, ChangedAt: r.At}
	return e, Refreshed{ID: e.ID, Changed: changed}
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#>*- "))
		if l != "" {
			if len(l) > 140 {
				l = l[:140]
			}
			return l
		}
	}
	return ""
}

// Vote sends one vote to the public tally and records it locally.
func (a *App) Vote(id string) (remote.VoteResult, error) {
	e, err := a.Get(id)
	if err != nil {
		return remote.VoteResult{}, err
	}
	c, err := remote.New()
	if err != nil {
		return remote.VoteResult{}, err
	}
	r, err := c.Vote(e.ID)
	if err != nil {
		return r, err
	}
	err = state.Update(func(s *state.State) error {
		s.Voted[e.ID] = time.Now().UTC()
		s.Counts[e.ID] = r.Count
		if _, ok := s.Tried[e.ID]; !ok {
			s.Tried[e.ID] = time.Now().UTC()
		}
		a.State = s
		return nil
	})
	return r, err
}

// Synced is what Sync fetched.
type Synced struct {
	Counts  library.Counts `json:"counts"`
	Added   []library.ID   `json:"added"`   // new entries fetched from the public site
	Updated []library.ID   `json:"updated"` // entries whose file changed to the public site's copy
	Removed []library.ID   `json:"removed"` // untouched entries withdrawn by the public site
	Skipped []Skip         `json:"skipped"` // entries whose public copy could not be taken; the local copy stays
}

// Skip is one entry Sync left as it was, and why.
type Skip struct {
	ID     library.ID `json:"id"`
	Reason string     `json:"reason"`
}

func entryIDOfPath(p string) (library.ID, bool) {
	if strings.Contains(p, "/") || !strings.HasSuffix(p, ".md") {
		return "", false
	}
	return library.ParseID(strings.TrimSuffix(p, ".md"))
}

// Sync fetches the public vote counts and mirrors the live site's published library into the
// local library folder. Untouched entries are added, updated, or withdrawn to match the site;
// entries the person changed locally are kept. Copies installed earlier are not touched.
func (a *App) Sync() (Synced, error) {
	c, err := remote.New()
	if err != nil {
		return Synced{}, err
	}
	counts, err := c.Counts()
	if err != nil {
		return Synced{}, err
	}
	out := Synced{Counts: counts, Added: []library.ID{}, Updated: []library.ID{}, Removed: []library.ID{}, Skipped: []Skip{}}
	idx, err := c.Library()
	if err != nil {
		return out, err
	}
	old := readManifest(a.Lib.Dir)
	disk := map[string]bool{}
	onDisk := func(p string) (string, bool) {
		b, err := os.ReadFile(filepath.Join(a.Lib.Dir, filepath.FromSlash(p)))
		if err != nil {
			return "", false
		}
		disk[p] = true
		return digest(b), true
	}
	fetch, remove, next := planSync(idx.Files, old, onDisk)
	changed := false
	if len(fetch) > 0 {
		files, err := c.LibraryFiles(fetch)
		if err != nil {
			return out, err
		}
		for _, p := range fetch {
			content, ok := files[p]
			if !ok {
				if id, isEntry := entryIDOfPath(p); isEntry {
					out.Skipped = append(out.Skipped, Skip{id, "missing from the public site response"})
				}
				if prev, had := old[p]; had {
					next[p] = prev
				} else {
					delete(next, p)
				}
				continue
			}
			b := []byte(content)
			if digest(b) != idx.Files[p] {
				if id, isEntry := entryIDOfPath(p); isEntry {
					out.Skipped = append(out.Skipped, Skip{id, "the public copy does not match its hash"})
				}
				if prev, had := old[p]; had {
					next[p] = prev
				} else {
					delete(next, p)
				}
				continue
			}
			if err := writeAtomic(filepath.Join(a.Lib.Dir, filepath.FromSlash(p)), b); err != nil {
				return out, err
			}
			changed = true
			if id, isEntry := entryIDOfPath(p); isEntry {
				if disk[p] {
					out.Updated = append(out.Updated, id)
				} else {
					out.Added = append(out.Added, id)
				}
			}
		}
	}
	for _, p := range remove {
		if err := os.Remove(filepath.Join(a.Lib.Dir, filepath.FromSlash(p))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return out, err
		}
		changed = true
		if id, isEntry := entryIDOfPath(p); isEntry {
			out.Removed = append(out.Removed, id)
		}
	}
	if err := writeAtomic(filepath.Join(a.Lib.Dir, manifestName), next.encode()); err != nil {
		return out, err
	}
	if err := writeAtomic(filepath.Join(a.Lib.Dir, syncedName), []byte(fmt.Sprintf("%d\n", idx.Version))); err != nil {
		return out, err
	}
	if changed {
		if l, err := library.Open(a.Lib.Dir, library.LoadOptions{}); err == nil {
			a.Lib = l
		}
	}
	err = state.Update(func(s *state.State) error {
		s.Counts, s.CountsAt = counts, time.Now().UTC()
		a.State = s
		return nil
	})
	return out, err
}

// Approved is what an approval did: a submission became a library entry, or (Update) a held
// source change went live on the site and the local copy now follows it.
type Approved struct {
	Entry  library.Entry
	Update bool
}

// Approve publishes a pending submission on the live site (and syncs it locally), or makes a
// held source change live.
func (a *App) Approve(id string) (Approved, error) {
	c, err := remote.New()
	if err != nil {
		return Approved{}, err
	}
	entryID, err := c.ApproveSubmission(id)
	if err == nil {
		if _, err := a.Sync(); err != nil {
			return Approved{}, err
		}
		e, err := a.Get(string(entryID))
		return Approved{Entry: e}, err
	}
	if !errors.Is(err, remote.ErrNoSuch) {
		return Approved{}, err
	}
	if u, ok := findUpdate(c, id); ok {
		if err := c.ResolveUpdate(u.ID, true); err != nil {
			return Approved{}, err
		}
		if _, err := a.Sync(); err != nil {
			return Approved{}, err
		}
		e, err := a.Get(id)
		return Approved{Entry: e, Update: true}, err
	}
	return Approved{}, Fail(NotFound, "no pending submission or held update %q", id)
}

func findUpdate(c *remote.Client, id string) (remote.Update, bool) {
	us, err := c.Updates()
	if err != nil {
		return remote.Update{}, false
	}
	for _, u := range us {
		if string(u.ID) == id {
			return u, true
		}
	}
	return remote.Update{}, false
}

// Reject drops a submission, or a held update (the current text stays live).
func (a *App) Reject(id string) error {
	c, err := remote.New()
	if err != nil {
		return err
	}
	if u, ok := findUpdate(c, id); ok {
		return c.ResolveUpdate(u.ID, false)
	}
	return c.Resolve(id)
}

// Queue is everything waiting for the owner on the public site.
type Queue struct {
	Submissions []remote.Submission `json:"submissions"`
	Updates     []remote.Update     `json:"updates"`
}

func Pending() (Queue, error) {
	c, err := remote.New()
	if err != nil {
		return Queue{}, err
	}
	subs, err := c.Pending()
	if err != nil {
		return Queue{}, err
	}
	us, err := c.Updates()
	return Queue{Submissions: subs, Updates: us}, err
}

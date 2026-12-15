// Package cli is the agent-first command line. Every command takes --json, never prompts
// when stdin is not a terminal, and exits with a documented code (see app.Code).
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"charm.land/glamour/v2"
	"golang.org/x/term"

	"mysterion/internal/app"
	"mysterion/internal/library"
	"mysterion/internal/remote"
	"mysterion/internal/state"
	"mysterion/internal/tui"
	"mysterion/internal/web"
)

const usage = `mysterion (alias: mys): a library of prompts and agent skills

Usage: mys <command> [args] [--json] [--library DIR]

  search, s [words]   find saved skills (--public for public library, --all for both, --compact, --limit N)
  use, u <id...>      load one or more saved skills and record the pull ([--via router|bb|manual] [--public] [--note S])
  save, fav <id>      save (favorite) a public library entry into my library (~/.local/share/mysterion/skills)
  unsave, rm <id>     remove a saved entry from my library
  dir <id>            print an offloaded or local skill's folder path without recording a use
  route [prompt]      match a prompt against offloaded skills (<15ms; --hook reads hook JSON on stdin)
  read, r <id>        peek at an entry or offloaded skill without recording a use (--raw for body only)
  stats, uses         usage counts by source (--since 7d|24h|YYYY-MM-DD, --prune [--days 30], --recent N)
  next, n             print the top-ranked entry you have not tried, and mark it tried (--raw for body only)
  add                 add an entry: --category C and either --source URL (follow the link: its
                      text is read now and title/summary come from it) or a body from --file F
                      or stdin with --title T; also [--author A] [--summary S] [--kind K] [--id ID]
  classify <id> <c>   move an entry to category c
  vote, v <id>        vote for an entry on the public site (needs network)
  sync                fetch the public vote counts and the current text of linked entries
  refresh [id...]     re-read linked entries from their links (default: the ones you added)
  install, i <id>     copy an entry into your agent skills folder (--dir, default ~/.claude/skills)
  remove, rm <id>     take an installed entry back out
  list, ls --mine     what is on this machine: installed entries and skills only on this machine
  submit <name>       send a skill only on this machine for review (--category C, [--author A])
  web                 serve the page on http://127.0.0.1:7979 (--port N): your library and the public one
  categories, cats    list the 12 categories
  pending             owner: list, approve <id>, reject <id> public submissions and held source changes
  tui                 open the terminal UI (also: mys with no args in a terminal)

Exit codes: 0 ok, 1 internal, 2 usage, 3 not found, 4 conflict, 5 network,
6 refused, 7 nothing left. With --json, errors print {"error":{"code","message"}}.
`

type opts struct {
	json    bool
	library string
}

// Run executes one command and returns the exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
			args = []string{"tui"}
		} else {
			fmt.Fprint(stdout, usage)
			return int(app.Usage)
		}
	}
	cmd, rest := args[0], args[1:]
	o := &opts{}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.json, "json", false, "")
	fs.StringVar(&o.library, "library", "", "")
	out := &printer{o: o, w: stdout, ew: stderr}
	if canonical, ok := aliases[cmd]; ok {
		cmd = canonical
	}
	run, ok := commands[cmd]
	if !ok {
		if cmd == "help" || cmd == "-h" || cmd == "--help" {
			fmt.Fprint(stdout, usage)
			return 0
		}
		if hasFlag(rest, "json") {
			o.json = true
		}
		if sugs := library.SuggestWord(cmd, commandNames); len(sugs) > 0 {
			return out.fail(app.FailSuggest(app.Usage, sugs, "unknown command %q (did you mean: %s)", cmd, strings.Join(sugs, ", ")))
		}
		return out.fail(app.Fail(app.Usage, "unknown command %q (run: mysterion help)", cmd))
	}
	if cmd != "tui" && cmd != "web" {
		// A command lives for milliseconds: collecting garbage only costs time. The ceiling
		// keeps a runaway from taking the machine.
		debug.SetGCPercent(-1)
		debug.SetMemoryLimit(1 << 30)
	}
	c := &ctx{fs: fs, o: o, out: out, stdin: stdin, args: rest}
	err := run(c)
	if c.app != nil { // files that did not decode, when the command read the whole list
		for _, r := range c.app.Lib.Refused() {
			fmt.Fprintf(out.ew, "mysterion: skipped %s\n", r.Error())
		}
		if err == nil && c.app.Lib.Err() != nil {
			err = c.app.Lib.Err()
		}
	}
	if err != nil {
		return out.fail(app.AsFailure(err))
	}
	return 0
}

type ctx struct {
	fs    *flag.FlagSet
	o     *opts
	out   *printer
	stdin io.Reader
	args  []string
	pos   []string
	app   *app.App
}

// parse handles flags anywhere among positional arguments and checks the positional count.
func (c *ctx) parse(minPos, maxPos int) error {
	args := c.args
	for {
		if err := c.fs.Parse(args); err != nil {
			return app.Fail(app.Usage, "%v", err)
		}
		args = c.fs.Args()
		if len(args) == 0 {
			break
		}
		c.pos = append(c.pos, args[0])
		args = args[1:]
	}
	if len(c.pos) < minPos || (maxPos >= 0 && len(c.pos) > maxPos) {
		return app.Fail(app.Usage, "wrong number of arguments for %s (run: mysterion help)", c.fs.Name())
	}
	return nil
}

func (c *ctx) open(forSearch bool) (*app.App, error) {
	a, err := app.Open(c.o.library, forSearch)
	if err != nil {
		return nil, err
	}
	c.app = a
	return a, nil
}

var commands map[string]func(*ctx) error

var aliases = map[string]string{
	"s": "search", "find": "search",
	"ls": "list",
	"r":  "read", "get": "read", "show": "read",
	"u":    "use",
	"uses": "stats",
	"n":    "next",
	"v":    "vote",
	"i":      "install",
	"save":   "install",
	"fav":    "install",
	"star":   "install",
	"rm":     "remove",
	"unsave": "remove",
	"unfav":  "remove",
	"unstar": "remove",
	"cats": "categories",
}

var commandNames = []string{
	"search", "list", "read", "use", "dir", "route", "stats", "submit", "web", "next", "add",
	"classify", "vote", "sync", "refresh", "install", "remove",
	"categories", "pending", "tui", "help",
}

func init() {
	commands = map[string]func(*ctx) error{
		"search": cmdSearch, "list": cmdList, "read": cmdRead, "use": cmdUse, "dir": cmdDir, "route": cmdRoute, "stats": cmdStats, "submit": cmdSubmit, "web": cmdWeb, "next": cmdNext, "add": cmdAdd,
		"classify": cmdClassify, "vote": cmdVote, "sync": cmdSync, "refresh": cmdRefresh, "install": cmdInstall,
		"remove": cmdRemove, "categories": cmdCategories, "pending": cmdPending, "tui": cmdTUI,
	}
}

// ---------- JSON shapes (stable, documented in skill/SKILL.md) ----------

type engagementJSON struct {
	Count  int64  `json:"count"`
	Metric string `json:"metric"`
	URL    string `json:"url"`
	Date   string `json:"date"`
}

type entryJSON struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Author     string          `json:"author"`
	Summary    string          `json:"summary"`
	Kind       string          `json:"kind"`
	Category   string          `json:"category"`
	Votes      int64           `json:"votes"`
	Origin     string          `json:"origin"` // seed | contributed
	Source     string          `json:"source,omitempty"`
	License    string          `json:"license,omitempty"` // SPDX id, link-only, or empty for contributed
	LinkOnly   bool            `json:"link_only"`
	NeedsFiles bool            `json:"needs_files,omitempty"` // skill uses other files from its folder: install refuses
	Text       textJSON        `json:"text"`
	Engagement *engagementJSON `json:"engagement"`
	Tried      bool            `json:"tried"`
	Installed  string          `json:"installed,omitempty"`        // install path
	InstHash   string          `json:"installed_hash,omitempty"`   // text the installed copy was made from
	Update     bool            `json:"update_available,omitempty"` // the text changed since it was installed: install again to take it
	Rank       int             `json:"rank,omitempty"`             // list --mine only: place in the public ranking
	Body       *string         `json:"body,omitempty"`             // read and next only
	Path       string          `json:"path,omitempty"`             // read and next only
}

// textJSON says where the body comes from: followed (a copy of the link's text, kept up to
// date), pasted, or withheld (no licence to keep it: read it at source).
type textJSON struct {
	Mode      string `json:"mode"`
	Hash      string `json:"hash,omitempty"`
	ReadAt    string `json:"read_at,omitempty"`
	ChangedAt string `json:"changed_at,omitempty"` // a read found this text changed, on this date
	FailedAt  string `json:"failed_at,omitempty"`  // latest read failed; the body is the copy from read_at
}

func toJSON(a *app.App, e library.Entry, full bool) entryJSON {
	j := entryJSON{ID: string(e.ID), Title: e.Title, Author: e.Author, Summary: e.Summary, Kind: string(e.Kind), Category: string(e.Category),
		Votes: a.State.Counts[e.ID], Source: e.Source, LinkOnly: e.IsLinkOnly(), NeedsFiles: e.NeedsFiles}
	switch t := e.Text.(type) {
	case library.Followed:
		j.Text = textJSON{Mode: "followed", Hash: t.Hash, ReadAt: t.ReadAt.Format(time.RFC3339)}
		if !t.ChangedAt.IsZero() {
			j.Text.ChangedAt = t.ChangedAt.Format(time.RFC3339)
		}
		if !t.FailedAt.IsZero() {
			j.Text.FailedAt = t.FailedAt.Format(time.RFC3339)
		}
	case library.Pasted:
		j.Text = textJSON{Mode: "pasted", Hash: e.BodyHash()}
	case library.Withheld:
		j.Text = textJSON{Mode: "withheld"}
	}
	switch o := e.Origin.(type) {
	case library.Seed:
		j.Origin = "seed"
		j.Engagement = &engagementJSON{o.Engagement.Count, o.Engagement.Metric, o.Engagement.URL, o.Engagement.Date}
		switch l := o.License.(type) {
		case library.Copied:
			j.License = l.SPDX
		case library.LinkOnly:
			j.License = "link-only"
		}
	case library.Contributed:
		j.Origin = "contributed"
	}
	_, j.Tried = a.State.Tried[e.ID]
	if in, ok := a.State.Installed[e.ID]; ok {
		j.Installed, j.InstHash = in.Path, in.Hash
		j.Update = a.Stale(e)
	}
	if full {
		b := e.Body
		j.Body = &b
		j.Path = a.Lib.Path(e.ID)
	}
	return j
}

// ---------- commands ----------

func cmdSearch(c *ctx) error {
	cat := c.fs.String("category", "", "")
	kind := c.fs.String("kind", "", "")
	limit := c.fs.Int("limit", 20, "")
	compact := c.fs.Bool("compact", false, "")
	publicOnly := c.fs.Bool("public", false, "")
	includeAll := c.fs.Bool("all", false, "")
	if err := c.parse(0, -1); err != nil {
		return err
	}
	f := library.Filter{Query: strings.Join(c.pos, " ")}
	if *cat != "" {
		cc, ok := library.ParseCategory(*cat)
		if !ok {
			return app.Fail(app.Usage, "category %q is not one of: %s", *cat, strings.Join(library.CategoryIDs(), ", "))
		}
		f.Category = cc
	}
	if *kind != "" {
		k, ok := library.ParseKind(*kind)
		if !ok {
			return app.Fail(app.Usage, "kind must be prompt or skill")
		}
		f.Kind = k
	}
	a, err := c.open(f.Query != "")
	if err != nil {
		return err
	}
	allSaved, _ := a.Bundles()
	hasSaved := len(allSaved) > 0
	// Default: search only my saved/favorited library when saved skills exist, unless --public/--all/--category/--library is passed.
	searchSaved := !*publicOnly && f.Category == "" && f.Kind != library.KindPrompt
	searchPublic := *publicOnly || *includeAll || f.Category != "" || c.o.library != "" || !hasSaved

	var bundles []app.Bundle
	if searchSaved {
		bundles = a.SearchBundles(f.Query)
	}
	var res []library.Entry
	var total int
	if searchPublic {
		res, total = a.SearchN(f, max(0, *limit))
	}
	seen := make(map[library.ID]bool, len(bundles))
	for _, b := range bundles {
		seen[b.ID] = true
	}
	// Filter out public library entries already covered by a saved bundle of the same ID.
	if len(seen) > 0 && len(res) > 0 {
		filtered := res[:0]
		for _, e := range res {
			if !seen[e.ID] {
				filtered = append(filtered, e)
			}
		}
		total -= len(res) - len(filtered)
		res = filtered
	}
	total += len(bundles)
	if *limit > 0 && len(bundles)+len(res) > *limit {
		if len(bundles) >= *limit {
			bundles = bundles[:*limit]
			res = nil
		} else {
			res = res[:*limit-len(bundles)]
		}
	}
	if c.o.json {
		items := make([]entryJSON, 0, len(bundles)+len(res))
		for _, b := range bundles {
			j := entryJSON{
				ID:       string(b.ID),
				Title:    b.Title,
				Summary:  b.Summary,
				Kind:     "skill",
				Category: "saved",
				Origin:   "saved",
				Path:     b.Dir,
			}
			if in, ok := a.State.Installed[b.ID]; ok {
				j.Installed, j.InstHash = in.Path, in.Hash
			}
			if _, ok := a.State.Tried[b.ID]; ok {
				j.Tried = true
			}
			items = append(items, j)
		}
		for _, e := range res {
			items = append(items, toJSON(a, e, false))
		}
		return c.out.json(map[string]any{"total": total, "results": items})
	}
	if total == 0 {
		if !searchPublic {
			fmt.Fprintln(c.out.w, "No matches in my library (use --public to search the public library).")
		} else {
			fmt.Fprintln(c.out.w, "No matches.")
		}
		return nil
	}
	for _, b := range bundles {
		if *compact {
			fmt.Fprintf(c.out.w, "%s [saved] %s\n", b.ID, b.Summary)
			continue
		}
		mark := " "
		if _, ok := a.State.Tried[b.ID]; ok {
			mark = "✓"
		}
		fmt.Fprintf(c.out.w, "%s %-40s %-10s      %s\n", mark, b.ID, "saved", b.Summary)
	}
	for _, e := range res {
		if *compact {
			fmt.Fprintf(c.out.w, "%s [%s] %s\n", e.ID, e.Category, e.Summary)
			continue
		}
		mark := " "
		if _, ok := a.State.Tried[e.ID]; ok {
			mark = "✓"
		}
		fmt.Fprintf(c.out.w, "%s %-40s %-10s %4d▲  %s\n", mark, e.ID, e.Category, a.State.Counts[e.ID], e.Summary)
	}
	shown := len(bundles) + len(res)
	if total > shown && !*compact {
		fmt.Fprintf(c.out.w, "… %d more (use --limit 0 for all)\n", total-shown)
	}
	return nil
}

func cmdRead(c *ctx) error {
	raw := c.fs.Bool("raw", false, "")
	if err := c.parse(1, 1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	if b, matched, ok := a.GetBundle(c.pos[0]); ok {
		if matched && !c.o.json && !*raw {
			fmt.Fprintf(c.out.ew, "mysterion: matched %q -> %s\n", c.pos[0], b.ID)
		}
		if c.o.json {
			return c.out.json(b)
		}
		if *raw {
			fmt.Fprint(c.out.w, b.RenderBody())
			return nil
		}
		fmt.Fprintf(c.out.w, "# %s\n\nOffloaded skill: %s\n\n---\n\n%s", b.Title, b.Dir, b.RenderBody())
		return nil
	}
	e, err := a.Get(c.pos[0])
	matched := false
	if err != nil {
		// Not an exact library id: check skills only on this machine first, then fuzzy library match.
		if s, lerr := a.Local(c.pos[0]); lerr == nil {
			if c.o.json {
				return c.out.json(localJSON{LocalSkill: s, OnlyHere: true})
			}
			if *raw {
				fmt.Fprint(c.out.w, s.Body)
				return nil
			}
			fmt.Fprintf(c.out.w, "# %s\n\nOnly on this machine: %s\n`mysterion submit %s --category C` sends it to the public library for review.\n\n---\n\n%s\n", s.Title, s.Path, s.Name, s.Body)
			return nil
		}
		e, matched, err = a.Resolve(c.pos[0])
		if err != nil {
			return err
		}
	}
	if matched && !c.o.json && !*raw {
		fmt.Fprintf(c.out.ew, "mysterion: matched %q -> %s\n", c.pos[0], e.ID)
	}
	if c.o.json {
		return c.out.json(toJSON(a, e, true))
	}
	if *raw {
		fmt.Fprint(c.out.w, e.Body)
		return nil
	}
	return c.out.entry(a, e)
}

func cmdUse(c *ctx) error {
	note := c.fs.String("note", "", "")
	via := c.fs.String("via", "manual", "")
	allowPublic := c.fs.Bool("public", false, "")
	if err := c.parse(1, -1); err != nil {
		return err
	}
	if *via != "manual" && *via != "router" && *via != "bb" {
		return app.Fail(app.Usage, "--via must be manual, router, or bb")
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	allSaved, _ := a.Bundles()
	savedOnly := len(allSaved) > 0 && !*allowPublic && c.o.library == ""

	type resolvedItem struct {
		id       string
		dir      string
		hasFiles bool
		body     string
		jsonObj  any
		used     state.UseEvent
	}
	items := make([]resolvedItem, 0, len(c.pos))
	for _, query := range c.pos {
		if b, _, ok := a.GetBundle(query); ok {
			ev, rerr := state.RecordUse(b.ID, cwd, *note, *via)
			if rerr != nil {
				return rerr
			}
			items = append(items, resolvedItem{
				id:       string(b.ID),
				dir:      b.Dir,
				hasFiles: len(b.Files) > 0,
				body:     b.RenderBody(),
				jsonObj:  b,
				used:     ev,
			})
			continue
		}
		if s, lerr := a.Local(query); lerr == nil {
			ev, rerr := state.RecordUse(library.ID(s.Name), cwd, *note, *via)
			if rerr != nil {
				return rerr
			}
			items = append(items, resolvedItem{
				id:      s.Name,
				dir:     filepath.Dir(s.Path),
				body:    s.Body,
				jsonObj: localJSON{LocalSkill: s, OnlyHere: true},
				used:    ev,
			})
			continue
		}
		if savedOnly {
			var sugs []string
			for _, b := range a.SearchBundles(query) {
				sugs = append(sugs, string(b.ID))
				if len(sugs) >= 5 {
					break
				}
			}
			hint := "run `mys s --public` and `mys save <id>` to add from the public library"
			if e, _, rerr := a.Resolve(query); rerr == nil {
				hint = fmt.Sprintf("found %q in the public library; run `mys save %s` or `mys use --public %s`", e.ID, e.ID, e.ID)
			}
			if len(sugs) > 0 {
				return app.FailSuggest(app.NotFound, sugs, "no saved skill %q (did you mean: %s; %s)", query, strings.Join(sugs, ", "), hint)
			}
			return app.Fail(app.NotFound, "no saved skill %q (%s)", query, hint)
		}
		e, ev, _, uerr := a.Use(query, cwd, *note, *via)
		if uerr != nil {
			return uerr
		}
		items = append(items, resolvedItem{
			id:      string(e.ID),
			body:    e.Body,
			jsonObj: toJSON(a, e, true),
			used:    ev,
		})
	}

	if c.o.json {
		if len(items) == 1 {
			return c.out.json(map[string]any{"entry": items[0].jsonObj, "used": items[0].used})
		}
		entries := make([]any, len(items))
		used := make([]state.UseEvent, len(items))
		for i, it := range items {
			entries[i] = it.jsonObj
			used[i] = it.used
		}
		return c.out.json(map[string]any{"entries": entries, "used": used})
	}
	if len(items) == 1 {
		fmt.Fprint(c.out.w, items[0].body)
		return nil
	}
	// Multi-ID: emit a compact skill-dir header at line 1 so companion paths survive tool truncation.
	wroteHeader := false
	for _, it := range items {
		if it.hasFiles && it.dir != "" {
			fmt.Fprintf(c.out.w, "<!-- skill-dir: %s => %s -->\n", it.id, it.dir)
			wroteHeader = true
		}
	}
	if wroteHeader {
		fmt.Fprintln(c.out.w)
	}
	for i, it := range items {
		if i > 0 {
			fmt.Fprint(c.out.w, "\n---\n\n")
		}
		fmt.Fprint(c.out.w, it.body)
	}
	return nil
}

func cmdDir(c *ctx) error {
	if err := c.parse(1, 1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	if b, _, ok := a.GetBundle(c.pos[0]); ok {
		if c.o.json {
			return c.out.json(map[string]any{"id": b.ID, "dir": b.Dir, "files": b.Files})
		}
		fmt.Fprintln(c.out.w, b.Dir)
		return nil
	}
	if s, lerr := a.Local(c.pos[0]); lerr == nil {
		dir := filepath.Dir(s.Path)
		if c.o.json {
			return c.out.json(map[string]any{"id": s.Name, "dir": dir})
		}
		fmt.Fprintln(c.out.w, dir)
		return nil
	}
	return app.Fail(app.NotFound, "no folder-backed skill %q", c.pos[0])
}

func cmdRoute(c *ctx) error {
	hook := c.fs.Bool("hook", false, "")
	limit := c.fs.Int("limit", 2, "")
	skillsDir := c.fs.String("skills", "", "")
	rulesPath := c.fs.String("rules", "", "")
	if err := c.parse(0, -1); err != nil {
		return err
	}
	prompt := strings.Join(c.pos, " ")
	if *hook {
		raw, err := io.ReadAll(io.LimitReader(c.stdin, 1<<20))
		if err != nil || len(raw) == 0 {
			return nil
		}
		var payload struct {
			Prompt string `json:"prompt"`
		}
		if json.Unmarshal(raw, &payload) == nil && strings.TrimSpace(payload.Prompt) != "" {
			prompt = payload.Prompt
		} else {
			prompt = string(raw)
		}
	}
	if strings.TrimSpace(prompt) == "" {
		if *hook {
			return nil
		}
		if c.o.json {
			return c.out.json(map[string]any{"matches": []app.RouteMatch{}})
		}
		return nil
	}
	matches, err := app.Route(prompt, app.RouteOptions{
		SkillsDir:        *skillsDir,
		RulesPath:        *rulesPath,
		Limit:            *limit,
		SkipMachineWakes: *hook,
	})
	if err != nil {
		if *hook {
			return nil
		}
		return err
	}
	if *hook {
		if len(matches) == 0 {
			return nil
		}
		fmt.Fprintln(c.out.w, "Offloaded skill match (load with `mys use <id> --via router` if applicable):")
		for _, m := range matches {
			summary := m.Summary
			if len(summary) > 140 {
				summary = summary[:137] + "..."
			}
			fmt.Fprintf(c.out.w, "- %s: %s\n", m.ID, summary)
		}
		return nil
	}
	if c.o.json {
		if matches == nil {
			matches = []app.RouteMatch{}
		}
		return c.out.json(map[string]any{"matches": matches})
	}
	for _, m := range matches {
		fmt.Fprintf(c.out.w, "%s\t%d\t%s\t%s\n", m.ID, m.Score, m.Reason, m.Summary)
	}
	return nil
}

func cmdStats(c *ctx) error {
	sinceStr := c.fs.String("since", "", "")
	recent := c.fs.Int("recent", 10, "")
	prune := c.fs.Bool("prune", false, "")
	days := c.fs.Int("days", 30, "")
	if err := c.parse(0, 0); err != nil {
		return err
	}
	var since time.Time
	if *sinceStr != "" {
		var err error
		if since, err = parseSince(*sinceStr); err != nil {
			return app.Fail(app.Usage, "invalid --since %q (use e.g. 7d, 24h, or 2026-12-01)", *sinceStr)
		}
	} else if *prune && *days > 0 {
		since = time.Now().UTC().AddDate(0, 0, -*days)
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	res, err := a.Stats(since, max(0, *recent), *prune)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(res)
	}
	if res.Total == 0 && !*prune {
		fmt.Fprintln(c.out.w, "No recorded uses yet. Load a skill with `mys use <id>` to track it.")
		return nil
	}
	if res.Total > 0 {
		if res.BBUses > 0 {
			fmt.Fprintf(c.out.w, "%s across %s (%d router, %d bb, %d manual)\n\n",
				plural(res.Total, "use"), plural(res.Unique, "entry"), res.RouterUses, res.BBUses, res.ManualUses)
		} else {
			fmt.Fprintf(c.out.w, "%s across %s (%d router, %d manual)\n\n",
				plural(res.Total, "use"), plural(res.Unique, "entry"), res.RouterUses, res.ManualUses)
		}
		for _, r := range res.Rows {
			cat := r.Category
			if cat == "" {
				cat = "local"
			}
			where := ""
			if r.LastCWD != "" {
				where = "  " + filepath.Base(r.LastCWD)
			}
			via := fmt.Sprintf("(%dr/%dm)", r.RouterCount, r.ManualCount)
			if res.BBUses > 0 {
				via = fmt.Sprintf("(%dr/%db/%dm)", r.RouterCount, r.BBCount, r.ManualCount)
			}
			fmt.Fprintf(c.out.w, "%4dx %-12s %-38s %-10s  %s%s\n", r.Count, via, r.ID, cat, r.LastAt.Local().Format("2006-01-02 15:04"), where)
		}
	}
	if *prune {
		if res.Total > 0 {
			fmt.Fprintln(c.out.w)
		}
		if len(res.Unused) == 0 {
			fmt.Fprintf(c.out.w, "0 unused offloaded skills in the last %d days.\n", *days)
		} else {
			fmt.Fprintf(c.out.w, "%d unused offloaded skills (0 pulls in last %d days):\n", len(res.Unused), *days)
			for _, id := range res.Unused {
				fmt.Fprintf(c.out.w, "  %s\n", id)
			}
		}
	}
	return nil
}

func parseSince(s string) (time.Time, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || n < 0 {
			return time.Time{}, fmt.Errorf("bad days")
		}
		return time.Now().UTC().AddDate(0, 0, -n), nil
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return time.Now().UTC().Add(-d), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("bad since")
}

// localJSON is a skill found in the skills folder that Mysterion did not install.
type localJSON struct {
	app.LocalSkill
	OnlyHere bool `json:"only_on_this_machine"`
}

// cmdList is search over the public library, or with --mine what is on this machine:
// installed entries (in ranked order) and skills only on this machine. --mine needs no network.
func cmdList(c *ctx) error {
	if !hasFlag(c.args, "mine") {
		return cmdSearch(c)
	}
	c.fs.Bool("mine", true, "")
	if err := c.parse(0, 0); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	m, err := a.Mine(false)
	if err != nil {
		return err
	}
	if c.o.json {
		inst := make([]entryJSON, len(m.Installed))
		for i, e := range m.Installed {
			inst[i] = toJSON(a, e, false)
			inst[i].Rank = m.Rank[e.ID]
		}
		local := make([]localJSON, len(m.Local))
		for i, s := range m.Local {
			local[i] = localJSON{LocalSkill: s, OnlyHere: true}
		}
		return c.out.json(map[string]any{"installed": inst, "only_on_this_machine": local, "skill_dirs": a.SkillDirs()})
	}
	if m.Len() == 0 {
		fmt.Fprintln(c.out.w, "Nothing installed yet.")
		return nil
	}
	for _, e := range m.Installed {
		note := ""
		if a.Stale(e) {
			note = "  (source changed: mysterion install " + string(e.ID) + ")"
		}
		fmt.Fprintf(c.out.w, "  %-40s %-10s %4d▲%s\n", e.ID, e.Category, a.State.Counts[e.ID], note)
	}
	for _, s := range m.Local {
		fmt.Fprintf(c.out.w, "  %-40s only on this machine\n", s.Name)
	}
	return nil
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--"+name || a == "-"+name || a == "--"+name+"=true" {
			return true
		}
	}
	return false
}

func cmdSubmit(c *ctx) error {
	cat := c.fs.String("category", "", "")
	author := c.fs.String("author", defaultAuthor(), "")
	if err := c.parse(1, 1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	id, err := a.Submit(c.pos[0], *cat, *author)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(map[string]any{"submitted": c.pos[0], "pending_id": id})
	}
	fmt.Fprintf(c.out.w, "Sent %s for review; it stays private until approved. Your copy is unchanged.\n", c.pos[0])
	return nil
}

func cmdWeb(c *ctx) error {
	port := c.fs.Int("port", 7979, "")
	if err := c.parse(0, 0); err != nil {
		return err
	}
	return web.Serve(c.o.library, *port, c.out.w)
}

func cmdNext(c *ctx) error {
	cat := c.fs.String("category", "", "")
	raw := c.fs.Bool("raw", false, "")
	if err := c.parse(0, 0); err != nil {
		return err
	}
	var cc library.Category
	if *cat != "" {
		var ok bool
		if cc, ok = library.ParseCategory(*cat); !ok {
			return app.Fail(app.Usage, "category %q is not one of: %s", *cat, strings.Join(library.CategoryIDs(), ", "))
		}
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	e, err := a.Next(cc)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(toJSON(a, e, true))
	}
	if *raw {
		fmt.Fprint(c.out.w, e.Body)
		return nil
	}
	return c.out.entry(a, e)
}

func cmdAdd(c *ctx) error {
	var n app.NewEntry
	c.fs.StringVar(&n.Title, "title", "", "")
	c.fs.StringVar(&n.Summary, "summary", "", "")
	c.fs.StringVar(&n.Author, "author", defaultAuthor(), "")
	c.fs.StringVar(&n.Category, "category", "", "")
	c.fs.StringVar(&n.Kind, "kind", "prompt", "")
	c.fs.StringVar(&n.Source, "source", "", "")
	c.fs.StringVar(&n.ID, "id", "", "")
	file := c.fs.String("file", "", "")
	if err := c.parse(0, 0); err != nil {
		return err
	}
	if n.Category == "" {
		return app.Fail(app.Usage, "add needs --category (one of: %s)", strings.Join(library.CategoryIDs(), ", "))
	}
	var body []byte
	var err error
	switch {
	case *file != "" && *file != "-":
		body, err = os.ReadFile(*file)
		if err != nil {
			return app.Fail(app.NotFound, "cannot read --file: %v", err)
		}
	case *file == "-" || !isTTY(c.stdin):
		body, err = io.ReadAll(io.LimitReader(c.stdin, 1<<20))
		if err != nil {
			return err
		}
	case n.Source == "":
		return app.Fail(app.Usage, "add needs --source URL to follow, or a body from --file F or piped on stdin")
	}
	if strings.TrimSpace(string(body)) != "" && n.Title == "" {
		return app.Fail(app.Usage, "add with a pasted body needs --title")
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	n.Body = string(body)
	e, err := a.Add(n)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(toJSON(a, e, true))
	}
	fmt.Fprintf(c.out.w, "Added %s (%s) at %s\n", e.ID, e.Category, a.Lib.Path(e.ID))
	return nil
}

func cmdClassify(c *ctx) error {
	if err := c.parse(2, 2); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	target, _, err := a.Resolve(c.pos[0])
	if err != nil {
		return err
	}
	e, err := a.Classify(string(target.ID), c.pos[1])
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(toJSON(a, e, false))
	}
	fmt.Fprintf(c.out.w, "%s is now in %s\n", e.ID, e.Category)
	return nil
}

func cmdVote(c *ctx) error {
	if err := c.parse(1, 1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	target, _, err := a.Resolve(c.pos[0])
	if err != nil {
		return err
	}
	r, err := a.Vote(string(target.ID))
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(r)
	}
	if r.Counted {
		fmt.Fprintf(c.out.w, "Voted for %s. It now has %d votes.\n", r.Prompt, r.Count)
	} else {
		fmt.Fprintf(c.out.w, "Already voted for %s from this address; it has %d votes.\n", r.Prompt, r.Count)
	}
	return nil
}

func cmdSync(c *ctx) error {
	if err := c.parse(0, 0); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	r, err := a.Sync()
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(r)
	}
	fmt.Fprintf(c.out.w, "Fetched vote counts for %s; %s added, %s updated, %s removed.\n",
		plural(len(r.Counts), "entry"), plural(len(r.Added), "entry"), plural(len(r.Updated), "entry"), plural(len(r.Removed), "entry"))
	for _, id := range r.Added {
		fmt.Fprintf(c.out.w, "  added %s\n", id)
	}
	for _, id := range r.Updated {
		fmt.Fprintf(c.out.w, "  updated %s\n", id)
	}
	for _, id := range r.Removed {
		fmt.Fprintf(c.out.w, "  removed %s\n", id)
	}
	for _, sk := range r.Skipped {
		fmt.Fprintf(c.out.w, "  kept %s as it was: %s\n", sk.ID, sk.Reason)
	}
	return nil
}

func cmdRefresh(c *ctx) error {
	if err := c.parse(0, -1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	rs, err := a.Refresh(c.pos)
	if err != nil {
		return err
	}
	if c.o.json {
		if rs == nil {
			rs = []app.Refreshed{}
		}
		return c.out.json(map[string]any{"refreshed": rs})
	}
	if len(rs) == 0 {
		fmt.Fprintln(c.out.w, "Nothing to refresh: no entries you added follow a link.")
	}
	for _, r := range rs {
		switch {
		case r.Error != "":
			fmt.Fprintf(c.out.w, "%s: could not read the link (%s); kept the last good copy\n", r.ID, r.Error)
		case r.Changed:
			fmt.Fprintf(c.out.w, "%s: new text\n", r.ID)
		default:
			fmt.Fprintf(c.out.w, "%s: unchanged\n", r.ID)
		}
	}
	return nil
}

func cmdInstall(c *ctx) error {
	dir := c.fs.String("dir", "", "")
	if err := c.parse(1, 1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	target, _, err := a.Resolve(c.pos[0])
	if err != nil {
		return err
	}
	id := string(target.ID)
	r, err := a.Install(id, *dir)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(map[string]any{"id": id, "path": r.Path})
	}
	fmt.Fprintf(c.out.w, "Installed %s at %s\n", id, r.Path)
	return nil
}

func cmdRemove(c *ctx) error {
	if err := c.parse(1, 1); err != nil {
		return err
	}
	a, err := c.open(false)
	if err != nil {
		return err
	}
	p, err := a.Remove(c.pos[0])
	if err != nil {
		return err
	}
	if c.o.json {
		return c.out.json(map[string]any{"id": c.pos[0], "removed": p})
	}
	fmt.Fprintf(c.out.w, "Removed %s from %s\n", c.pos[0], p)
	return nil
}

func cmdCategories(c *ctx) error {
	if err := c.parse(0, 0); err != nil {
		return err
	}
	if c.o.json {
		type cj struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Blurb string `json:"blurb"`
		}
		var out []cj
		for _, x := range library.Categories() {
			out = append(out, cj{string(x.ID), x.Name, x.Blurb})
		}
		return c.out.json(map[string]any{"categories": out})
	}
	for _, x := range library.Categories() {
		fmt.Fprintf(c.out.w, "%-10s %s\n", x.ID, x.Blurb)
	}
	return nil
}

func cmdPending(c *ctx) error {
	if err := c.parse(0, 2); err != nil {
		return err
	}
	action := "list"
	if len(c.pos) > 0 {
		action = c.pos[0]
	}
	switch {
	case action == "list" && len(c.pos) <= 1:
		q, err := app.Pending()
		if err != nil {
			return err
		}
		if q.Submissions == nil {
			q.Submissions = []remote.Submission{}
		}
		if q.Updates == nil {
			q.Updates = []remote.Update{}
		}
		if c.o.json {
			return c.out.json(q)
		}
		if len(q.Submissions)+len(q.Updates) == 0 {
			fmt.Fprintln(c.out.w, "Nothing pending.")
		}
		for _, s := range q.Submissions {
			fmt.Fprintf(c.out.w, "%s  %-10s %s\n    %s\n", s.ID, s.Category, s.Title, s.Summary)
		}
		for _, u := range q.Updates {
			fmt.Fprintf(c.out.w, "%s  changed at its source (read %s, %s so far); approve to make it live\n", u.ID, u.ReadAt.Format("2006-01-02"), plural(int(u.Votes), "vote"))
		}
		return nil
	case (action == "approve" || action == "reject") && len(c.pos) == 2:
		a, err := c.open(false)
		if err != nil {
			return err
		}
		if action == "reject" {
			if err := a.Reject(c.pos[1]); err != nil {
				return err
			}
			if c.o.json {
				return c.out.json(map[string]any{"rejected": c.pos[1]})
			}
			fmt.Fprintf(c.out.w, "Rejected %s\n", c.pos[1])
			return nil
		}
		r, err := a.Approve(c.pos[1])
		if err != nil {
			return err
		}
		if c.o.json {
			return c.out.json(toJSON(a, r.Entry, true))
		}
		if r.Update {
			fmt.Fprintf(c.out.w, "The new text of %s is live on the site and in your library\n", r.Entry.ID)
		} else {
			fmt.Fprintf(c.out.w, "Approved %s as %s at %s (commit it to publish)\n", c.pos[1], r.Entry.ID, a.Lib.Path(r.Entry.ID))
		}
		return nil
	}
	return app.Fail(app.Usage, "use: mysterion pending [list | approve <id> | reject <id>] (submissions and held source changes)")
}

func cmdTUI(c *ctx) error {
	if err := c.parse(0, 0); err != nil {
		return err
	}
	if !isTTY(c.stdin) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return app.Fail(app.Usage, "the terminal UI needs a terminal; use the commands instead (mysterion help)")
	}
	a, err := c.open(true)
	if err != nil {
		return err
	}
	return tui.Run(a)
}

// ---------- output ----------

type printer struct {
	o  *opts
	w  io.Writer
	ew io.Writer
}

func (p *printer) json(v any) error {
	enc := json.NewEncoder(p.w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func (p *printer) fail(f *app.Failure) int {
	if p.o.json {
		errObj := map[string]any{"code": f.Code.Name(), "exit": int(f.Code), "message": f.Msg}
		if len(f.Suggestions) > 0 {
			errObj["suggestions"] = f.Suggestions
		}
		p.json(map[string]any{"error": errObj})
	} else {
		fmt.Fprintf(p.ew, "mysterion: %s\n", f.Msg)
	}
	return int(f.Code)
}

// entry prints an entry as markdown; rendered with Glamour on a terminal, raw otherwise.
func (p *printer) entry(a *app.App, e library.Entry) error {
	md := app.EntryMarkdown(e, a.State.Counts[e.ID], a.Stale(e))
	if f, ok := p.w.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		w, _, _ := term.GetSize(int(f.Fd()))
		if w <= 0 || w > 100 {
			w = 100
		}
		r, err := glamour.NewTermRenderer(glamour.WithStandardStyle("dark"), glamour.WithWordWrap(w-4))
		if err == nil {
			if s, err := r.Render(md); err == nil {
				fmt.Fprint(p.w, s)
				return nil
			}
		}
	}
	fmt.Fprint(p.w, md)
	return nil
}

func isTTY(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// defaultAuthor is the login name, so a local add is attributed without asking.
func defaultAuthor() string { return app.DefaultAuthor() }

// plural writes "1 vote", "2 votes", "3 entries".
func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	if strings.HasSuffix(word, "y") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(word, "y"))
	}
	return fmt.Sprintf("%d %ss", n, word)
}

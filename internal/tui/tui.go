// Package tui is the terminal UI: browse, search, read, vote, install, remove, classify,
// add and next, all over the same app jobs the CLI uses.
package tui

import (
	"fmt"
	"os/user"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"

	"mysterion/internal/app"
	"mysterion/internal/library"
)

// screen is the closed set of places the UI can be.
type screen int

const (
	browsing screen = iota
	reading
	picking // choosing a category, for classify or for the filter
	adding
)

// pickPurpose says what a category pick is for.
type pickPurpose int

const (
	pickFilter pickPurpose = iota
	pickClassify
)

// scope is which library the list shows: what is on this machine, or the public library.
type scope string

const (
	mine   scope = "mine"
	public scope = "public"
)

type model struct {
	a      *app.App
	w, h   int
	screen screen

	// browse. In My library the list is shown (installed entries) then local (skills only on
	// this machine); the cursor runs over both.
	scope    scope
	all      []library.Entry
	rank     map[library.ID]int
	shown    []library.Entry
	local    []app.LocalSkill
	mineN    int // size of My library, unfiltered, for the switch
	cursor   int
	offset   int
	search   textinput.Model
	typing   bool
	category library.Category

	// read
	view      viewport.Model
	readID    library.ID
	readLocal string         // set when the reader shows a skill only on this machine
	localOpen app.LocalSkill // that skill, with its text
	rendered  map[string]string

	// pick
	pick       pickPurpose
	pickCursor int
	back       screen

	// add
	fields []textinput.Model // title, summary, author, source
	addCat int
	body   textarea.Model
	focus  int // 0..3 fields, 4 category, 5 body

	status string
	isErr  bool
}

// voteDone carries a finished network vote back into Update.
type voteDone struct {
	id  library.ID
	msg string
	err error
}

func Run(a *app.App) error {
	m := newModel(a)
	_, err := tea.NewProgram(m).Run()
	return err
}

func newModel(a *app.App) *model {
	s := textinput.New()
	s.Placeholder = "search"
	s.Prompt = "/ "
	m := &model{a: a, search: s, view: viewport.New(), rendered: map[string]string{}, w: 80, h: 24}
	// The terminal opens where you left off; the first time, on My library when anything is
	// installed.
	switch scope(a.State.View) {
	case mine, public:
		m.scope = scope(a.State.View)
	default:
		m.scope = public
		if mn, err := a.Mine(false); err == nil && mn.Len() > 0 {
			m.scope = mine
		}
	}
	m.refresh()
	return m
}

// rows is how many rows the list has.
func (m *model) rows() int { return len(m.shown) + len(m.local) }

// selectedLocal is the skill only on this machine under the cursor, if that is what it is on.
func (m *model) selectedLocal() (app.LocalSkill, bool) {
	if m.screen == reading {
		for _, s := range m.local {
			if s.Name == m.readLocal {
				return s, m.readLocal != ""
			}
		}
		return app.LocalSkill{}, false
	}
	i := m.cursor - len(m.shown)
	if i >= 0 && i < len(m.local) {
		return m.local[i], true
	}
	return app.LocalSkill{}, false
}

// switchScope flips between My library and the Public library and remembers the choice.
func (m *model) switchScope() {
	if m.scope == mine {
		m.scope = public
	} else {
		m.scope = mine
	}
	m.cursor, m.offset, m.screen = 0, 0, browsing
	if err := m.a.SetView(string(m.scope)); err != nil {
		m.say(err, "")
	}
	m.refresh()
}

// refresh re-ranks; the cursor stays on the same row when it is still shown.
func (m *model) refresh() {
	var at string
	if m.cursor < len(m.shown) {
		at = string(m.shown[m.cursor].ID)
	} else if s, ok := m.selectedLocal(); ok {
		at = "local:" + s.Name
	}
	m.all = m.a.Ranked()
	m.rank = make(map[library.ID]int, len(m.all))
	for i, e := range m.all {
		m.rank[e.ID] = i + 1
	}
	m.shown = m.a.Search(library.Filter{Query: m.search.Value(), Category: m.category})
	m.local = nil
	mn, err := m.a.Mine(false)
	if err != nil {
		m.say(err, "")
	}
	m.mineN = mn.Len()
	if m.scope == mine {
		kept := m.shown[:0]
		for _, e := range m.shown {
			if _, ok := m.a.State.Installed[e.ID]; ok {
				kept = append(kept, e)
			}
		}
		m.shown = kept
		if m.category == "" {
			words := strings.Fields(strings.ToLower(m.search.Value()))
			for _, s := range mn.Local {
				hay := strings.ToLower(s.Name + " " + s.Title + " " + s.Summary)
				ok := true
				for _, w := range words {
					ok = ok && strings.Contains(hay, w)
				}
				if ok {
					m.local = append(m.local, s)
				}
			}
		}
	}
	for i, e := range m.shown {
		if string(e.ID) == at {
			m.cursor = i
		}
	}
	for i, s := range m.local {
		if "local:"+s.Name == at {
			m.cursor = len(m.shown) + i
		}
	}
	if m.cursor >= m.rows() {
		m.cursor = max(0, m.rows()-1)
	}
}

func (m *model) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m *model) selected() (library.Entry, bool) {
	if m.screen == reading || (m.screen == picking && m.back == reading) {
		if m.readLocal != "" {
			return library.Entry{}, false
		}
		return m.a.Lib.Get(m.readID)
	}
	if m.cursor < len(m.shown) {
		return m.shown[m.cursor], true
	}
	return library.Entry{}, false
}

func (m *model) say(err error, ok string) {
	if err != nil {
		m.status, m.isErr = app.AsFailure(err).Msg, true
		return
	}
	m.status, m.isErr = ok, false
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		theme = Mezzotint(msg.IsDark())
		m.rendered = map[string]string{}
		m.sync()
		return m, nil
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.sync()
		return m, nil
	case voteDone:
		m.say(msg.err, msg.msg)
		m.refresh()
		m.sync()
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.screen {
		case browsing:
			mm, cmd := m.updateBrowse(msg)
			m.sync()
			return mm, cmd
		case reading:
			return m.updateRead(msg)
		case picking:
			return m.updatePick(msg)
		case adding:
			return m.updateAdd(msg)
		}
	}
	if m.screen == reading {
		var cmd tea.Cmd
		m.view, cmd = m.view.Update(msg)
		return m, cmd
	}
	return m, nil
}

// actions shared by browse and read
func (m *model) action(key string) (tea.Cmd, bool) {
	e, ok := m.selected()
	if s, local := m.selectedLocal(); local && (key == "v" || key == "i" || key == "x" || key == "c") {
		m.status, m.isErr = s.Name+" is only on this machine: Mysterion does not vote on, move or remove it. To share it: mysterion submit "+s.Name+" --category C", false
		return nil, true
	}
	switch key {
	case "y":
		var id string
		if ok {
			id = string(e.ID)
		} else if s, local := m.selectedLocal(); local {
			id = s.Name
		}
		if id == "" {
			return nil, true
		}
		prompt := usePrompt(id)
		m.status, m.isErr = "Copied: "+prompt, false
		return copyCmd(prompt), true
	case "v":
		if !ok {
			return nil, true
		}
		m.status, m.isErr = "Voting for "+string(e.ID)+"…", false
		a := m.a
		return func() tea.Msg {
			r, err := a.Vote(string(e.ID))
			if err != nil {
				return voteDone{id: e.ID, err: err}
			}
			if r.Counted {
				return voteDone{id: e.ID, msg: "Voted"}
			}
			return voteDone{id: e.ID, msg: "Already counted"}
		}, true
	case "i":
		if ok {
			r, err := m.a.Install(string(e.ID), "")
			m.say(err, "Installed at "+r.Path)
			m.refresh()
		}
		return nil, true
	case "x":
		if ok {
			p, err := m.a.Remove(string(e.ID))
			m.say(err, "Removed "+p)
			m.refresh()
		}
		return nil, true
	case "c":
		if ok {
			m.back, m.screen, m.pick = m.screen, picking, pickClassify
			m.pickCursor = catIndex(e.Category)
		}
		return nil, true
	case "n":
		e, err := m.a.Next(m.category)
		if err != nil {
			m.say(err, "")
			return nil, true
		}
		if m.scope == mine { // Next untried draws from the public library
			m.switchScope()
		}
		m.refresh()
		m.openReader(e.ID)
		m.status, m.isErr = "Next up: "+e.Title+" (marked tried)", false
		return nil, true
	}
	return nil, false
}

func (m *model) updateBrowse(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if m.typing {
		switch key {
		case "enter", "down":
			m.typing = false
			m.search.Blur()
			return m, nil
		case "esc":
			m.typing = false
			m.search.Blur()
			m.search.SetValue("")
			m.refresh()
			return m, nil
		}
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(k)
		m.cursor, m.offset = 0, 0
		m.refresh()
		return m, cmd
	}
	switch key {
	case "q":
		return m, tea.Quit
	case "esc":
		if m.search.Value() != "" || m.category != "" {
			m.search.SetValue("")
			m.category = ""
			m.refresh()
		}
	case "/":
		m.typing = true
		return m, m.search.Focus()
	case "up", "k":
		m.cursor = max(0, m.cursor-1)
	case "down", "j":
		m.cursor = max(0, min(m.rows()-1, m.cursor+1))
	case "pgup":
		m.cursor = max(0, m.cursor-m.listHeight())
	case "pgdown":
		m.cursor = max(0, min(m.rows()-1, m.cursor+m.listHeight()))
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = max(0, m.rows()-1)
	case "tab":
		m.switchScope()
	case "enter", "right", "l":
		if e, ok := m.selected(); ok {
			m.openReader(e.ID)
		} else if s, ok := m.selectedLocal(); ok {
			m.screen = reading
			m.loadLocal(s)
		}
	case "f":
		m.back, m.screen, m.pick = browsing, picking, pickFilter
		m.pickCursor = catIndex(m.category)
	case "a":
		m.startAdd()
		return m, m.fields[0].Focus()
	case "d", "u", "ctrl+d", "ctrl+u":
		m.scrollText(key)
	default:
		cmd, _ := m.action(key)
		return m, cmd
	}
	return m, nil
}

// openReader moves focus to the reader, showing id.
func (m *model) openReader(id library.ID) {
	m.screen = reading
	m.load(id)
}

// loadLocal shows a skill only on this machine in the reader.
func (m *model) loadLocal(s app.LocalSkill) {
	first := m.readLocal != s.Name
	m.readLocal, m.readID = s.Name, ""
	full, err := m.a.Local(s.Name)
	if err != nil {
		m.say(err, "")
		return
	}
	m.localOpen = full
	w := m.bodyWidth()
	m.view.SetWidth(w)
	m.view.SetHeight(max(1, m.bodyHeight()-len(m.localHead(full, m.readerWidth()))))
	key := fmt.Sprintf("local:%s|%d", s.Name, w)
	out, ok := m.rendered[key]
	if !ok {
		out = renderBody(library.Entry{Title: full.Title, Body: full.Body, Text: library.Pasted{}}, w)
		m.rendered[key] = out
	}
	m.view.SetContent(out)
	if first {
		m.view.GotoTop()
	}
}

// localHead is the fixed part of the reader for a skill only on this machine.
func (m *model) localHead(s app.LocalSkill, w int) []string {
	head := []string{theme.Title.Render(trunc(spaced(s.Title), w-2)), theme.Meta.Render("only on this machine"), "",
		trunc(theme.Key.Render("$ mysterion submit "+s.Name+" --category C"), w-2), theme.Meta.Render(trunc("Not in the public library.", w-2))}
	return append(head, theme.Rule.Render(strings.Repeat("─", max(1, w-2))))
}

// sync keeps the reader showing what the layout needs: the cursor row while browsing on a
// wide terminal, the open prompt while reading.
func (m *model) sync() {
	switch {
	case (m.screen == reading || (m.screen == picking && m.back == reading)) && m.readLocal != "":
		if s, err := m.a.Local(m.readLocal); err == nil {
			m.loadLocal(s)
		}
	case m.screen == reading || (m.screen == picking && m.back == reading):
		m.load(m.readID)
	case m.wide():
		if e, ok := m.selected(); ok {
			m.load(e.ID)
		} else if s, ok := m.selectedLocal(); ok {
			m.loadLocal(s)
		}
	}
}

func (m *model) load(id library.ID) {
	e, ok := m.a.Lib.Get(id)
	if !ok {
		return
	}
	first := m.readID != id
	m.readID, m.readLocal = id, ""
	w := m.bodyWidth()
	m.view.SetWidth(w)
	m.view.SetHeight(max(1, m.bodyHeight()-len(m.readerHead(e, m.readerWidth()))))
	key := fmt.Sprintf("%s|%d", id, w)
	out, ok := m.rendered[key]
	if !ok {
		out = renderBody(e, w)
		m.rendered[key] = out
	}
	m.view.SetContent(out)
	if first {
		m.view.GotoTop()
	}
}

// bodyWidth leaves the reader's last column for the scroll mark.
func (m *model) bodyWidth() int { return max(10, m.readerWidth()-3) }

// readerHead is the part of the reader that stays put: title, facts, votes and install, how
// fresh the text is, with the plate beside it; then a rule.
func (m *model) readerHead(e library.Entry, w int) []string {
	textW := w - 2
	plateW := 0
	if w >= 64 && m.h >= 24 {
		plateW = 16
		textW = w - plateW - 4
	}
	var head []string
	title := spaced(e.Title)
	if lipgloss.Width(title) > textW {
		title = strings.ToUpper(e.Title)
	}
	for _, l := range strings.Split(lipgloss.NewStyle().Width(textW).Render(title), "\n") {
		head = append(head, theme.Title.Render(strings.TrimRight(l, " ")))
	}
	for _, l := range strings.Split(lipgloss.NewStyle().Width(textW).Render(strings.Join(app.Facts(e), " / ")), "\n") {
		head = append(head, theme.Meta.Render(strings.TrimRight(l, " ")))
	}
	head = append(head, "")
	mark := theme.VoteMark
	votes := fmt.Sprintf("%d votes", m.a.State.Counts[e.ID])
	if m.a.State.Counts[e.ID] == 1 {
		votes = "1 vote"
	}
	if _, ok := m.a.State.Voted[e.ID]; ok {
		mark, votes = "▲", votes+", voted"
	}
	act := theme.Votes.Render(mark+" "+votes) + "   "
	if in, ok := m.a.State.Installed[e.ID]; ok {
		act += theme.Key.Render("$ mysterion remove "+string(e.ID)) + "  " + theme.Meta.Render(theme.InstMark+" installed")
		if in.Hash != "" && in.Hash != e.BodyHash() {
			act += theme.Meta.Render(", older text")
		}
	} else if line := app.InstallLine(e); strings.HasPrefix(line, "$ ") {
		act += theme.Key.Render(line)
	} else {
		act += theme.Meta.Render(line)
	}
	head = append(head, trunc(act, textW))
	if n := app.TextNote(e); n != "" {
		head = append(head, theme.Meta.Render(trunc(n, textW)))
	}
	if plateW > 0 {
		pl := plate(string(e.ID), plateW, max(4, len(head)))
		for i := range head {
			if i < len(pl) {
				head[i] += strings.Repeat(" ", max(0, textW+2-lipgloss.Width(head[i]))) + pl[i]
			}
		}
	}
	return append(head, theme.Rule.Render(strings.Repeat("─", max(1, w-2))))
}

// renderBody is the scrolling text: markdown as headings, lists, quotes and code.
func renderBody(e library.Entry, w int) string {
	body := e.ReadingBody()
	if e.IsLinkOnly() {
		body = "_" + e.Summary + "_\n\nRead it at the source: " + e.Source
	}
	r, err := glamour.NewTermRenderer(glamour.WithStyles(theme.Markdown), glamour.WithWordWrap(min(100, max(20, w))))
	if err == nil {
		if s, err := r.Render(body); err == nil {
			body = s
		}
	}
	// Terminals disagree on the width of an emoji followed by the emoji presentation selector
	// (U+FE0F); without it every terminal draws the same width, so the scroll mark stays straight.
	return strings.ReplaceAll(strings.Trim(body, "\n"), "\uFE0F", "") + "\n"
}

// readerLines draws the reader pane: the fixed head, then the text window with a scroll mark
// on the right edge when the text is longer than the window.
func (m *model) readerLines(w, h int) []string {
	var head []string
	if m.readLocal != "" {
		head = m.localHead(m.localOpen, w)
	} else {
		e, ok := m.a.Lib.Get(m.readID)
		if !ok {
			return nil
		}
		head = m.readerHead(e, w)
	}
	view := strings.Split(m.view.View(), "\n")
	n := max(1, h-len(head))
	total := m.view.TotalLineCount()
	thumbAt, thumb := -1, 0
	if total > n {
		thumb = max(1, n*n/total)
		thumbAt = int(float64(n-thumb) * m.view.ScrollPercent())
	}
	out := head
	for i := 0; i < n; i++ {
		l := ""
		if i < len(view) {
			l = view[i]
		}
		if thumbAt >= 0 {
			l = trunc(l, w-2)
			l += strings.Repeat(" ", max(0, w-1-lipgloss.Width(l)))
			if i >= thumbAt && i < thumbAt+thumb {
				l += theme.Key.Render("┃")
			} else {
				l += theme.Rule.Render("│")
			}
		}
		out = append(out, l)
	}
	return out
}

func (m *model) scrollText(key string) bool {
	switch key {
	case "d", "ctrl+d":
		m.view.HalfPageDown()
	case "u", "ctrl+u":
		m.view.HalfPageUp()
	default:
		return false
	}
	return true
}

func (m *model) updateRead(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "q", "esc", "left", "h", "backspace":
		m.screen = browsing
		m.sync()
		return m, nil
	case "tab":
		m.switchScope()
		m.sync()
		return m, nil
	}
	if m.scrollText(k.String()) {
		return m, nil
	}
	if cmd, handled := m.action(k.String()); handled {
		return m, cmd
	}
	var cmd tea.Cmd
	m.view, cmd = m.view.Update(k)
	return m, cmd
}

func catIndex(c library.Category) int {
	for i, x := range library.Categories() {
		if x.ID == c {
			return i
		}
	}
	return 0
}

func (m *model) updatePick(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	cats := library.Categories()
	n := len(cats)
	if m.pick == pickFilter {
		n++ // last row: all categories
	}
	switch k.String() {
	case "esc", "q":
		m.screen = m.back
	case "up", "k":
		m.pickCursor = (m.pickCursor + n - 1) % n
	case "down", "j":
		m.pickCursor = (m.pickCursor + 1) % n
	case "enter":
		m.screen = m.back
		if m.pick == pickFilter {
			if m.pickCursor == len(cats) {
				m.category = ""
			} else {
				m.category = cats[m.pickCursor].ID
			}
			m.cursor = 0
			m.refresh()
			return m, nil
		}
		e, ok := m.selected()
		if !ok {
			return m, nil
		}
		ne, err := m.a.Classify(string(e.ID), string(cats[m.pickCursor].ID))
		m.say(err, fmt.Sprintf("%s is now in %s", ne.ID, ne.Category))
		if err == nil {
			if lib, err := library.Load(m.a.Lib.Dir, library.LoadOptions{ForSearch: true}); err == nil {
				m.a.Lib = lib
			}
			m.rendered = map[string]string{}
		}
		m.refresh()
		if m.screen == reading {
			m.openReader(e.ID)
		}
	}
	return m, nil
}

func (m *model) startAdd() {
	mk := func(ph string) textinput.Model {
		t := textinput.New()
		t.Placeholder = ph
		t.Prompt = ""
		t.SetWidth(max(20, m.w-16))
		return t
	}
	m.fields = []textinput.Model{mk(""), mk(""), mk(""), mk("https://")}
	m.fields[2].Placeholder = currentUser()
	m.body = textarea.New()
	m.body.Placeholder = "Paste the prompt here"
	m.body.SetWidth(max(20, m.w-4))
	m.body.SetHeight(max(3, m.h-14))
	m.addCat, m.focus, m.screen = 0, 0, adding
}

func (m *model) focusAdd() tea.Cmd {
	for i := range m.fields {
		m.fields[i].Blur()
	}
	m.body.Blur()
	switch {
	case m.focus < 4:
		return m.fields[m.focus].Focus()
	case m.focus == 5:
		return m.body.Focus()
	}
	return nil
}

func (m *model) updateAdd(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.screen = browsing
		m.status = "Add cancelled"
		return m, nil
	case "tab":
		m.focus = (m.focus + 1) % 6
		return m, m.focusAdd()
	case "shift+tab":
		m.focus = (m.focus + 5) % 6
		return m, m.focusAdd()
	case "ctrl+s":
		cats := library.Categories()
		cat := ""
		if m.addCat > 0 {
			cat = string(cats[m.addCat-1].ID)
		}
		e, err := m.a.Add(app.NewEntry{Title: m.fields[0].Value(), Summary: m.fields[1].Value(), Author: m.fields[2].Value(), Source: m.fields[3].Value(),
			Category: cat, Body: m.body.Value()})
		if err != nil {
			m.say(err, "")
			return m, nil
		}
		if lib, err := library.Load(m.a.Lib.Dir, library.LoadOptions{ForSearch: true}); err == nil {
			m.a.Lib = lib
		}
		m.refresh()
		m.say(nil, "Added "+string(e.ID))
		m.openReader(e.ID)
		return m, nil
	}
	if m.focus == 4 {
		n := len(library.Categories()) + 1
		switch k.String() {
		case "left", "h", "up":
			m.addCat = (m.addCat + n - 1) % n
		case "right", "l", "down", "space":
			m.addCat = (m.addCat + 1) % n
		}
		return m, nil
	}
	var cmd tea.Cmd
	if m.focus < 4 {
		m.fields[m.focus], cmd = m.fields[m.focus].Update(k)
	} else {
		m.body, cmd = m.body.Update(k)
	}
	return m, cmd
}

// ---------- views ----------

// wide terminals show the chart and the open prompt side by side.
func (m *model) wide() bool      { return m.w >= 100 }
func (m *model) listWidth() int  { return min(48, m.w/2-4) }
func (m *model) bodyHeight() int { return max(1, m.h-4) }
func (m *model) listHeight() int { return max(1, m.bodyHeight()/2) }
func (m *model) readerWidth() int {
	if m.wide() {
		return m.w - m.listWidth() - 4
	}
	return m.w
}

func (m *model) View() tea.View {
	var s string
	switch m.screen {
	case browsing, reading:
		s = m.viewMain()
	case picking:
		s = m.viewPick()
	case adding:
		s = m.viewAdd()
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}

func (m *model) header() string {
	left := " " + theme.Brand.Render(spaced("mysterion"))
	if m.screen == browsing || m.screen == reading {
		names := [2]string{"my library", "public library"}
		if m.w < 90 {
			names = [2]string{"mine", "public"}
		}
		tab := func(s scope, name string, n int) string {
			if m.scope == s {
				return theme.Key.Render(name) + " " + theme.Meta.Render(fmt.Sprint(n))
			}
			return theme.Help.Render(name) + " " + theme.Help.Render(fmt.Sprint(n))
		}
		left += "   " + tab(mine, names[0], m.mineN) + "   " + tab(public, names[1], len(m.all))
	}
	right := ""
	switch {
	case m.typing || m.search.Value() != "":
		right = m.search.View()
	case m.category != "":
		right = theme.Meta.Render(spaced(string(m.category)))
	}
	if m.category != "" && (m.typing || m.search.Value() != "") {
		right = theme.Meta.Render(spaced(string(m.category))) + "   " + right
	}
	gap := max(1, m.w-lipgloss.Width(left)-lipgloss.Width(right)-1)
	return trunc(left+strings.Repeat(" ", gap)+right, m.w) + "\n" + theme.Rule.Render(strings.Repeat("─", m.w))
}

func (m *model) footer(help string) string {
	st := ""
	if m.status != "" {
		style := theme.Status
		if m.isErr {
			style = theme.Error
		}
		st = " " + style.Render(trunc(m.status, m.w-2))
	}
	return st + "\n " + help
}

// keys renders "k label" pairs, keys in ink and labels dimmed, cut to the width.
func keys(w int, pairs ...string) string {
	var b strings.Builder
	width := 1
	for i := 0; i+1 < len(pairs); i += 2 {
		part := theme.Key.Render(pairs[i]) + " " + theme.Help.Render(pairs[i+1])
		pw := lipgloss.Width(pairs[i]) + 1 + lipgloss.Width(pairs[i+1]) + 3
		if width+pw > w {
			break
		}
		b.WriteString(part + "   ")
		width += pw
	}
	return b.String()
}

func trunc(s string, w int) string {
	if w < 2 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func (m *model) viewMain() string {
	var b strings.Builder
	b.WriteString(m.header() + "\n")
	bh := m.bodyHeight()
	var body []string
	switch {
	case m.wide():
		list := m.listLines(m.listWidth(), bh)
		reader := m.readerLines(m.readerWidth(), bh)
		sep := theme.Rule.Render("│")
		for i := 0; i < bh; i++ {
			l, r := "", ""
			if i < len(list) {
				l = list[i]
			}
			if i < len(reader) {
				r = reader[i]
			}
			body = append(body, l+strings.Repeat(" ", max(0, m.listWidth()+1-lipgloss.Width(l)))+sep+"  "+r)
		}
	case m.screen == reading:
		body = m.readerLines(m.readerWidth(), bh)
	default:
		body = m.listLines(m.w, bh)
	}
	for i := 0; i < bh; i++ {
		if i < len(body) {
			b.WriteString(body[i])
		}
		b.WriteString("\n")
	}
	if m.screen == reading {
		b.WriteString(m.footer(keys(m.w-2, "y", "copy prompt", "d/u", "scroll", "v", "vote", "i", "install", "x", "remove", "c", "classify", "n", "next untried", "tab", "library", "esc", "list")))
	} else {
		b.WriteString(m.footer(keys(m.w-2, "j/k", "move", "y", "copy prompt", "enter", "read", "d/u", "scroll", "/", "search", "tab", "library", "v", "vote", "i", "install", "x", "remove", "n", "next untried", "a", "add", "f", "filter", "c", "classify", "q", "quit")))
	}
	return b.String()
}

// listLines draws the chart: two lines a row, rank and title, then category and marks.
func (m *model) listLines(w, h int) []string {
	lh := max(1, h/2)
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+lh {
		m.offset = m.cursor - lh + 1
	}
	if m.rows() == 0 {
		msg := "No matches"
		if m.scope == mine && m.search.Value() == "" && m.category == "" {
			msg = "Nothing installed yet. tab shows the public library."
		}
		return []string{"", " " + theme.Category.Render(msg)}
	}
	rankW := len(fmt.Sprint(len(m.all)))
	var out []string
	for i := m.offset; i < min(m.rows(), m.offset+lh); i++ {
		if i >= len(m.shown) {
			s := m.local[i-len(m.shown)]
			titleW := max(4, w-rankW-5)
			line1 := fmt.Sprintf(" %*s  %s", rankW, "", trunc(s.Title, titleW))
			line2 := fmt.Sprintf(" %*s  %s", rankW, "", "only on this machine")
			if i == m.cursor {
				pad := func(l string) string { return l + strings.Repeat(" ", max(0, w-1-lipgloss.Width(l))) }
				out = append(out, theme.Selected.Render(pad(line1)), theme.Selected.Render(pad(line2)))
				continue
			}
			out = append(out, theme.Row.Render(line1), theme.Category.Render(line2))
			continue
		}
		e := m.shown[i]
		votes := fmt.Sprintf("%s %d", theme.VoteMark, m.a.State.Counts[e.ID])
		titleW := max(4, w-rankW-lipgloss.Width(votes)-5)
		title := trunc(e.Title, titleW)
		marks := string(e.Category) + ", by " + e.Author
		if _, ok := m.a.State.Tried[e.ID]; ok {
			marks += "  " + theme.TriedMark + " tried"
		}
		if _, ok := m.a.State.Installed[e.ID]; ok {
			marks += "  " + theme.InstMark + " installed"
		}
		pad := strings.Repeat(" ", max(0, titleW-lipgloss.Width(title)))
		line1 := fmt.Sprintf(" %*d  %s%s  %s ", rankW, m.rank[e.ID], title, pad, votes)
		line2 := fmt.Sprintf(" %*s  %s", rankW, "", trunc(marks, titleW))
		line2 += strings.Repeat(" ", max(0, lipgloss.Width(line1)-lipgloss.Width(line2)))
		if i == m.cursor {
			out = append(out, theme.Selected.Render(line1), theme.Selected.Render(line2))
			continue
		}
		out = append(out,
			fmt.Sprintf(" %s  %s%s  %s ", theme.Rank.Render(fmt.Sprintf("%*d", rankW, m.rank[e.ID])), theme.Row.Render(title), pad, theme.Votes.Render(votes)),
			fmt.Sprintf(" %*s  %s", rankW, "", theme.Category.Render(trunc(marks, titleW))))
	}
	return out
}

func (m *model) viewPick() string {
	var b strings.Builder
	title := "filter"
	if m.pick == pickClassify {
		e, _ := m.selected()
		title = "move " + string(e.ID) + " to"
	}
	b.WriteString(m.header() + "\n\n")
	b.WriteString(" " + theme.Title.Render(trunc(spaced(title), m.w-2)) + "\n\n")
	cats := library.Categories()
	for i, c := range cats {
		line := fmt.Sprintf("  %-10s ", c.ID)
		if i == m.pickCursor {
			b.WriteString(theme.Selected.Render(line) + " " + theme.Meta.Render(trunc(c.Blurb, m.w-14)) + "\n")
			continue
		}
		b.WriteString(theme.Row.Render(line) + " " + theme.Meta.Render(trunc(c.Blurb, m.w-14)) + "\n")
	}
	if m.pick == pickFilter {
		line := "  all        "
		if m.pickCursor == len(cats) {
			line = theme.Selected.Render(line)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + m.footer(keys(m.w-2, "↑↓", "choose", "enter", "apply", "esc", "cancel")))
	return b.String()
}

func (m *model) viewAdd() string {
	var b strings.Builder
	b.WriteString(m.header() + "\n\n")
	b.WriteString(" " + theme.Title.Render(spaced("add yours")) + "\n\n")
	labels := []string{"title", "summary", "author", "source"}
	for i, f := range m.fields {
		l := theme.Label.Render(fmt.Sprintf(" %-9s", labels[i]))
		if m.focus == i {
			l = theme.Focused.Render(fmt.Sprintf(" %-9s", labels[i]))
		}
		b.WriteString(l + " " + f.View() + "\n")
	}
	cl := theme.Label.Render(fmt.Sprintf(" %-9s", "category"))
	if m.focus == 4 {
		cl = theme.Focused.Render(fmt.Sprintf(" %-9s", "category"))
	}
	cat := "auto"
	if m.addCat > 0 {
		cat = string(library.Categories()[m.addCat-1].ID)
	}
	b.WriteString(cl + " ◀ " + theme.Row.Render(cat) + " ▶\n\n")
	bl := theme.Label.Render(" text")
	if m.focus == 5 {
		bl = theme.Focused.Render(" text")
	}
	b.WriteString(bl + "\n" + m.body.View() + "\n")
	b.WriteString(m.footer(keys(m.w-2, "tab", "next field", "←→", "category", "ctrl+s", "save", "esc", "cancel")))
	return b.String()
}

func currentUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

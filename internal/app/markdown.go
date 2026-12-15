package app

import (
	"fmt"
	"strings"
	"time"

	"mysterion/internal/library"
)

// Facts is the one line of facts every reading view shows under the title. Category is not
// here: lists show it beside each title.
func Facts(e library.Entry) []string {
	f := []string{"by " + e.Author, string(e.Kind)}
	if s, ok := e.Origin.(library.Seed); ok {
		metric := s.Engagement.Metric
		if strings.HasPrefix(metric, "GitHub stars") {
			metric = "stars"
		}
		f = append(f, fmt.Sprintf("%s %s", Thousands(s.Engagement.Count), metric))
		switch l := s.License.(type) {
		case library.Copied:
			f = append(f, l.SPDX)
		case library.LinkOnly:
			f = append(f, "link only")
		}
	}
	return f
}

// TextNote says how fresh the text is, or "" for pasted text.
func TextNote(e library.Entry) string {
	t, ok := e.Text.(library.Followed)
	if !ok {
		return ""
	}
	day := func(x time.Time) string { return x.UTC().Format("2006-01-02") }
	if !t.FailedAt.IsZero() {
		return fmt.Sprintf("Could not read the link on %s; showing the copy read %s.", day(t.FailedAt), day(t.ReadAt))
	}
	if !t.ChangedAt.IsZero() {
		return "Changed at the link on " + day(t.ChangedAt) + "."
	}
	return "Unchanged at the link since " + day(t.ReadAt) + "."
}

// StaleNote tells someone whose installed copy is older than the text what to do. Their copy
// changes only on their word.
func StaleNote(e library.Entry) string {
	return "The source changed since you installed it; `mysterion install " + string(e.ID) + "` takes the new text."
}

// InstallLine is the install command, or why there is none.
func InstallLine(e library.Entry) string {
	switch {
	case e.IsLinkOnly():
		return "No licence lets Mysterion keep this text: read and install it at the source."
	case e.NeedsFiles:
		return "This skill uses other files from its folder: install it from the source."
	}
	return "$ mysterion install " + string(e.ID)
}

func Thousands(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// EntryMarkdown is the reading view of `read` and `next`: title, facts, votes and install
// above the text; the text last.
func EntryMarkdown(e library.Entry, votes int64, stale bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", e.Title)
	fmt.Fprintf(&b, "%s · %s\n\n", strings.Join(Facts(e), " / "), e.Category)
	fmt.Fprintf(&b, "%d votes · `%s`\n\n", votes, InstallLine(e))
	if e.Source != "" {
		fmt.Fprintf(&b, "Source: %s  \n", e.Source)
	}
	if n := TextNote(e); n != "" {
		fmt.Fprintf(&b, "%s  \n", n)
	}
	if stale {
		fmt.Fprintf(&b, "%s  \n", StaleNote(e))
	}
	b.WriteString("\n---\n\n")
	if e.IsLinkOnly() {
		fmt.Fprintf(&b, "_%s_\n", e.Summary)
		return b.String()
	}
	body := e.ReadingBody()
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

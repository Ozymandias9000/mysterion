package app

import (
	"net/url"
	"path"
	"strings"

	"mysterion/internal/library"
)

// inferKind reads the source and text: a SKILL.md link, or text carrying a skill's name and
// description front matter, is a skill; anything else is a prompt.
func inferKind(source, body string) library.Kind {
	if source != "" {
		if u, err := url.Parse(source); err == nil && strings.EqualFold(path.Base(strings.TrimRight(u.Path, "/")), "SKILL.md") {
			return library.KindSkill
		}
	}
	if strings.HasPrefix(body, "---\n") && strings.Contains(body, "\nname:") && strings.Contains(body, "\ndescription:") {
		return library.KindSkill
	}
	return library.KindPrompt
}

// inferAuthor takes the repository owner from a GitHub link, so adding a public skill does
// not ask who made it. Other links fall back to the local login.
func inferAuthor(source string) string {
	if source == "" {
		return ""
	}
	u, err := url.Parse(source)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch strings.ToLower(u.Host) {
	case "github.com", "raw.githubusercontent.com":
		if len(parts) > 0 && parts[0] != "" {
			return parts[0]
		}
	}
	return ""
}

// categoryKeywords maps each fixed category to words that point at it. Scoring title and
// summary above body keeps a long repeated phrase in the text from deciding alone.
var categoryKeywords = map[library.Category][]string{
	"coding":    {"code", "coding", "implement", "implementation", "refactor", "refactoring", "function", "functions", "api", "library", "framework", "compiler", "syntax", "programming", "developer", "software", "feature", "features", "type", "types"},
	"debugging": {"debug", "debugging", "bug", "bugs", "error", "errors", "failure", "fails", "crash", "crashes", "broken", "diagnose", "diagnosis", "troubleshooting", "reproduce", "cause", "fix", "fixing"},
	"review":    {"review", "reviews", "reviewing", "reviewer", "critique", "diff", "patch", "pull", "pr", "feedback", "audit", "standards"},
	"testing":   {"test", "tests", "testing", "qa", "verify", "verification", "coverage", "assertion", "assertions", "e2e", "unit", "mock", "regression", "spec"},
	"planning":  {"plan", "plans", "planning", "spec", "specs", "specification", "architecture", "roadmap", "breakdown", "milestone", "milestones", "requirement", "requirements", "strategy", "proposal", "task", "tasks"},
	"agents":    {"agent", "agents", "skill", "skills", "prompt", "prompts", "workflow", "workflows", "orchestration", "subagent", "subagents", "harness", "llm", "mcp", "tool", "tools", "claude", "codex", "chatgpt", "openai", "anthropic"},
	"writing":   {"write", "writing", "prose", "edit", "editing", "editor", "copy", "copywriting", "docs", "documentation", "blog", "article", "essay", "rewrite", "tone", "grammar", "style", "draft"},
	"research":  {"research", "search", "source", "sources", "cite", "citation", "references", "investigate", "investigation", "gather", "literature", "survey", "findings", "evidence", "web"},
	"design":    {"design", "designs", "designing", "ui", "ux", "layout", "layouts", "visual", "css", "color", "colors", "typography", "animation", "animations", "interface", "frontend", "accessibility", "mockup", "wireframe", "component"},
	"data":      {"data", "sql", "database", "databases", "spreadsheet", "spreadsheets", "csv", "analytics", "metrics", "statistics", "chart", "charts", "query", "queries", "pipeline", "dataset", "pandas", "excel"},
	"learning":  {"learn", "learning", "teach", "teaching", "tutor", "tutoring", "study", "studying", "practice", "flashcard", "flashcards", "curriculum", "explain", "explanation", "understand", "lesson"},
	"thinking":  {"think", "thinking", "reason", "reasoning", "decision", "decisions", "idea", "ideas", "brainstorm", "brainstorming", "question", "questions", "premise", "assumptions", "ambitious", "deeper", "problem", "problems", "solution", "solutions", "move", "prior", "baseline", "expert", "bar", "scope", "argue", "argument", "opinion"},
}

// inferCategory picks the category whose keyword list best matches the entry. With no signal
// a skill is filed under agents and a prompt under thinking.
func inferCategory(title, summary, body string, kind library.Kind) library.Category {
	scores := map[library.Category]int{}
	score := func(text string, weight int) {
		words := wordSet(text)
		for cat, keys := range categoryKeywords {
			for _, k := range keys {
				if words[k] {
					scores[cat] += weight
				}
			}
		}
	}
	score(title, 20)
	score(summary, 8)
	score(body, 1)
	best := library.Category("")
	bestScore := 0
	for _, c := range library.Categories() {
		if n := scores[c.ID]; n > bestScore {
			best, bestScore = c.ID, n
		}
	}
	if best != "" {
		return best
	}
	if kind == library.KindSkill {
		return "agents"
	}
	return "thinking"
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out[strings.ToLower(b.String())] = true
			b.Reset()
		}
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

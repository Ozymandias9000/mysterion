package app

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// RouteRule defines optional explicit matching signals for a skill ID, loaded from
// <skills_dir>/.route-rules.json (or $MYSTERION_ROUTE_RULES).
type RouteRule struct {
	Slash   []string   `json:"slash,omitempty"`   // extra /command triggers (without leading /)
	Phrases []string   `json:"phrases,omitempty"` // case-insensitive substring or wildcard phrases
	All     [][]string `json:"all,omitempty"`     // each inner slice: all words must appear in prompt
	Regex   []string   `json:"regex,omitempty"`   // Go regexes (case-insensitive by default if no flags)
}

// RouteMatch is one skill suggested by Route.
type RouteMatch struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
	Dir     string `json:"dir,omitempty"`
	Score   int    `json:"score"`
	Reason  string `json:"reason"`
}

// RouteOptions controls prompt routing.
type RouteOptions struct {
	SkillsDir        string
	RulesPath        string
	Limit            int  // default 2
	MinScore         int  // default 260
	SkipMachineWakes bool // when true, ignore phrase/all/id triggers on system wake envelopes
}

var (
	reSlashCmd     = regexp.MustCompile(`(?:^|[\s(\["'])/([a-z][a-z0-9-]{1,40})\b`)
	reMysRef       = regexp.MustCompile(`(?:^|[\s(\["'])mys\s+/?([a-z][a-z0-9-]{1,40})\b`)
	reDoubleQuoted = regexp.MustCompile(`"([^"\n]{4,80})"`)
	reSingleQuoted = regexp.MustCompile(`'([^'\n]{4,80})'`)
)

var machineWakePrefixes = []string{
	"[bb system]",
	"[bb message ",
	"[supervisor]",
	"bb check ",
	"[bb check ",
}

// isMachineWake reports whether prompt is an automated inter-thread, supervisor, or check wake.
func isMachineWake(prompt string) bool {
	p := strings.ToLower(strings.TrimSpace(prompt))
	for _, pref := range machineWakePrefixes {
		if strings.HasPrefix(p, pref) {
			return true
		}
	}
	return false
}

// Route scores prompt against all offloaded skill bundles and returns up to Limit matches
// at or above MinScore. Returns nil for routine prompts that need no specialized skill.
func Route(prompt string, opt RouteOptions) ([]RouteMatch, error) {
	p := strings.TrimSpace(prompt)
	if p == "" {
		return nil, nil
	}
	if opt.SkillsDir == "" {
		d, err := BundlesDir()
		if err != nil {
			return nil, err
		}
		opt.SkillsDir = d
	}
	if opt.Limit <= 0 {
		opt.Limit = 2
	}
	if opt.MinScore <= 0 {
		opt.MinScore = 260
	}
	bundles, err := LoadBundles(opt.SkillsDir)
	if err != nil || len(bundles) == 0 {
		return nil, err
	}
	rules := loadRouteRules(opt.SkillsDir, opt.RulesPath)
	if opt.SkipMachineWakes && isMachineWake(p) {
		return nil, nil
	}
	return RouteBundles(p, bundles, rules, opt.Limit, opt.MinScore), nil
}

func loadRouteRules(skillsDir, explicitPath string) map[string]RouteRule {
	paths := []string{}
	if explicitPath != "" {
		paths = append(paths, explicitPath)
	}
	if env := os.Getenv("MYSTERION_ROUTE_RULES"); env != "" {
		paths = append(paths, env)
	}
	if skillsDir != "" {
		paths = append(paths, filepath.Join(skillsDir, ".route-rules.json"))
		paths = append(paths, filepath.Join(filepath.Dir(skillsDir), "route-rules.json"))
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m map[string]RouteRule
		if json.Unmarshal(data, &m) == nil {
			return m
		}
	}
	return nil
}

// RouteBundles scores prompt against bundles + optional rules. Exported for fast in-process evals.
func RouteBundles(prompt string, bundles []Bundle, rules map[string]RouteRule, limit, minScore int) []RouteMatch {
	pLower := strings.ToLower(prompt)
	pTokens := tokenSet(pLower)
	slashes := extractSlashes(pLower)
	mysRefs := extractMysRefs(pLower)

	var matches []RouteMatch
	for _, b := range bundles {
		id := strings.ToLower(string(b.ID))
		rule := rules[id]
		score, reason := scoreBundle(prompt, pLower, pTokens, slashes, mysRefs, b, rule)
		if score >= minScore {
			matches = append(matches, RouteMatch{
				ID:      string(b.ID),
				Summary: b.Summary,
				Dir:     b.Dir,
				Score:   score,
				Reason:  reason,
			})
		}
	}
	slices.SortFunc(matches, func(a, b RouteMatch) int {
		if a.Score != b.Score {
			return cmp.Compare(b.Score, a.Score)
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

func scoreBundle(prompt, pLower string, pTokens, slashes, mysRefs map[string]bool, b Bundle, rule RouteRule) (int, string) {
	id := strings.ToLower(string(b.ID))
	descLower := strings.ToLower(b.Summary)

	// 1. Explicit slash command or `mys <id>` reference: exact first.
	if slashes[id] {
		return 1000, "slash:/" + id
	}
	if mysRefs[id] {
		return 1000, "mys:" + id
	}
	slashAliases := make([]string, 0, len(rule.Slash)+2)
	for _, s := range rule.Slash {
		sl := strings.ToLower(strings.TrimPrefix(s, "/"))
		slashAliases = append(slashAliases, sl)
		if slashes[sl] {
			return 1000, "slash:/" + sl
		}
		if mysRefs[sl] {
			return 1000, "mys:" + sl
		}
	}
	for s := range extractSlashes(descLower) {
		slashAliases = append(slashAliases, s)
		if slashes[s] {
			return 1000, "slash:/" + s
		}
		if mysRefs[s] {
			return 1000, "mys:" + s
		}
	}

	// 1b. Typo-tolerant fuzzy match on explicit `/<tok>` or `mys <tok>` (e.g. `mys /be-lusional`).
	if len(slashes) > 0 || len(mysRefs) > 0 {
		targets := append([]string{id}, slashAliases...)
		for tok := range slashes {
			if fuzzyExplicitMatch(tok, targets) {
				return 930, "fuzzy-slash:/" + tok
			}
		}
		for tok := range mysRefs {
			if fuzzyExplicitMatch(tok, targets) {
				return 930, "fuzzy-mys:" + tok
			}
		}
	}

	// 2. Explicit skill ID mention in prompt.
	if strings.Contains(id, "-") && containsWordOrSlug(pLower, id) {
		return 950, "id:" + id
	}
	if !strings.Contains(id, "-") && len(id) >= 5 && isDistinctiveID(id) && pTokens[id] {
		return 900, "id:" + id
	}

	best := 0
	reason := ""

	// 3. Explicit regex rules (e.g. Slack archive URLs).
	for _, pat := range rule.Regex {
		rx, err := regexp.Compile("(?i)" + pat)
		if err == nil && rx.MatchString(prompt) {
			if 850 > best {
				best, reason = 850, "regex:"+pat
			}
		}
	}

	// 4. Explicit rule phrases (supports `X` / `Y` or `*` wildcard between words).
	for _, ph := range rule.Phrases {
		if matchPhrase(pLower, strings.ToLower(ph)) {
			if 700 > best {
				best, reason = 700, "phrase:"+ph
			}
		}
	}

	// 5. Explicit rule required-word combinations (`all`).
	for _, group := range rule.All {
		if len(group) == 0 {
			continue
		}
		ok := true
		for _, term := range group {
			tl := strings.ToLower(term)
			if strings.Contains(tl, " ") {
				if !strings.Contains(pLower, tl) {
					ok = false
					break
				}
			} else if !hasTokenOrPrefix(pTokens, pLower, tl) {
				ok = false
				break
			}
		}
		if ok {
			sc := 500 + 40*len(group)
			if sc > best {
				best, reason = sc, "all:"+strings.Join(group, "+")
			}
		}
	}

	// 6. Auto-extracted quoted trigger phrases from SKILL.md description.
	for _, ph := range extractQuotedPhrases(descLower) {
		if matchPhrase(pLower, ph) {
			if 650 > best {
				best, reason = 650, "desc-phrase:"+ph
			}
		}
	}

	return best, reason
}

func isDistinctiveID(id string) bool {
	// Generic single English words should not fire on plain mention (only via /slash or phrases).
	switch id {
	case "how", "why", "bro", "correct", "reflect", "sharpen", "swarm", "arena", "architect", "interrogate":
		return false
	}
	return true
}

func extractSlashes(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range reSlashCmd.FindAllStringSubmatch(s, -1) {
		if len(m) >= 2 {
			out[m[1]] = true
		}
	}
	return out
}

func extractMysRefs(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range reMysRef.FindAllStringSubmatch(s, -1) {
		if len(m) >= 2 {
			tok := m[1]
			// Skip CLI subcommand words so "mys use foo" or "mys s bar" doesn't treat the verb as a skill.
			switch tok {
			case "use", "u", "s", "search", "find", "r", "read", "show", "get", "dir", "stats", "uses", "route", "ls", "list", "skill", "skills":
				continue
			}
			out[tok] = true
		}
	}
	return out
}

func fuzzyExplicitMatch(tok string, targets []string) bool {
	if len(tok) < 4 {
		return false
	}
	maxDist := 1
	if len(tok) >= 6 {
		maxDist = 2
	}
	for _, t := range targets {
		if len(t) < 4 {
			continue
		}
		diff := len(tok) - len(t)
		if diff < -maxDist || diff > maxDist {
			continue
		}
		if routeDamerau(tok, t, maxDist) <= maxDist {
			return true
		}
	}
	return false
}

func routeDamerau(a, b string, limit int) int {
	la, lb := len(a), len(b)
	if la-lb > limit || lb-la > limit {
		return limit + 1
	}
	prev2 := make([]int, lb+1)
	prev1 := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev1[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		rowMin := curr[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := prev1[j] + 1
			if ins := curr[j-1] + 1; ins < v {
				v = ins
			}
			if sub := prev1[j-1] + cost; sub < v {
				v = sub
			}
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				if tr := prev2[j-2] + 1; tr < v {
					v = tr
				}
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > limit {
			return limit + 1
		}
		prev2, prev1, curr = prev1, curr, prev2
	}
	return prev1[lb]
}

func extractQuotedPhrases(descLower string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		ph := strings.TrimSpace(raw)
		// Strip trailing punctuation like "?" so `"debug fast?"` matches `"debug fast"`.
		ph = strings.TrimRight(ph, "?!.,;:")
		if len(ph) < 5 || strings.HasPrefix(ph, "/") {
			return
		}
		// Skip single generic words like "why" or "grill" (too noisy on their own).
		if !strings.Contains(ph, " ") && len(ph) < 8 {
			return
		}
		if !seen[ph] {
			seen[ph] = true
			out = append(out, ph)
		}
	}
	for _, m := range reDoubleQuoted.FindAllStringSubmatch(descLower, -1) {
		add(m[1])
	}
	for _, m := range reSingleQuoted.FindAllStringSubmatch(descLower, -1) {
		add(m[1])
	}
	return out
}

func matchPhrase(pLower, ph string) bool {
	ph = strings.TrimSpace(ph)
	if ph == "" {
		return false
	}
	// Support placeholder tokens ` x ` / ` y ` or ` * ` as short wildcards (up to 40 chars).
	parts := splitWildcard(ph)
	if len(parts) > 1 {
		pos := 0
		for i, part := range parts {
			if part == "" {
				continue
			}
			idx := strings.Index(pLower[pos:], part)
			if idx < 0 {
				return false
			}
			if i > 0 && idx > 48 {
				return false
			}
			pos += idx + len(part)
		}
		return true
	}
	return containsWordOrSlug(pLower, ph)
}

func splitWildcard(ph string) []string {
	for _, tok := range []string{" * ", " x ", " y "} {
		if strings.Contains(ph, tok) {
			return strings.Split(ph, tok)
		}
	}
	return []string{ph}
}

func containsWordOrSlug(hay, needle string) bool {
	i := 0
	for {
		idx := strings.Index(hay[i:], needle)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(needle)
		leftOK := start == 0 || !isWordChar(hay[start-1])
		rightOK := end == len(hay) || !isWordChar(hay[end])
		if leftOK && rightOK {
			return true
		}
		i = start + 1
	}
}

func isWordChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func tokenSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '+')
	}) {
		if tok != "" {
			out[tok] = true
			if strings.Contains(tok, "-") {
				for _, part := range strings.Split(tok, "-") {
					if part != "" {
						out[part] = true
					}
				}
			}
		}
	}
	return out
}

func hasTokenOrPrefix(tokens map[string]bool, pLower, term string) bool {
	if strings.HasSuffix(term, "*") {
		pref := strings.TrimSuffix(term, "*")
		for t := range tokens {
			if strings.HasPrefix(t, pref) {
				return true
			}
		}
		return false
	}
	if tokens[term] {
		return true
	}
	return containsWordOrSlug(pLower, term)
}

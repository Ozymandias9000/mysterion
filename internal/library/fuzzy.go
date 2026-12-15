package library

import (
	"cmp"
	"slices"
	"strings"
)

// fuzzySearch ranks entries when exact substring search finds nothing. Every query word
// must fuzzy-match the entry's ID, title, summary, author, or category.
func fuzzyScoreRecord(r *indexed, words []string) int {
	if len(words) == 0 {
		return 0
	}
	id := strings.ToLower(r.ID)
	title := strings.ToLower(r.Title)
	summary := strings.ToLower(r.Summary)
	author := strings.ToLower(r.Author)
	cat := strings.ToLower(r.Category)

	idNorm := stripNonAlnum(id)
	titleNorm := stripNonAlnum(title)
	tokens := recordTokens(id, title, summary, author, cat)

	total := 0
	for _, w := range words {
		best := fuzzyWordScore(w, id, title, summary, author, cat, idNorm, titleNorm, tokens)
		if best == 0 {
			return -1
		}
		total += best
	}
	return total
}

func fuzzyWordScore(w, id, title, summary, author, cat, idNorm, titleNorm string, tokens []string) int {
	// Exact substring on metadata fields.
	switch {
	case strings.Contains(id, w):
		return 100
	case strings.Contains(title, w):
		return 95
	case strings.Contains(summary, w):
		return 85
	case strings.Contains(cat, w) || strings.Contains(author, w):
		return 80
	}
	wNorm := stripNonAlnum(w)
	if len(wNorm) >= 3 {
		if strings.Contains(idNorm, wNorm) {
			return 90
		}
		if strings.Contains(titleNorm, wNorm) {
			return 85
		}
	}

	best := 0
	maxDist := editLimit(len(w))
	if maxDist > 0 {
		for _, tok := range tokens {
			if absInt(len(tok)-len(w)) > maxDist {
				continue
			}
			d := damerau(w, tok, maxDist)
			if d <= maxDist {
				sc := 65 - 15*(d-1)
				if sc > best {
					best = sc
				}
			}
		}
	}
	if best == 0 && len(wNorm) >= 3 {
		if isSubseq(wNorm, idNorm) {
			best = 35
		} else if isSubseq(wNorm, titleNorm) {
			best = 25
		}
	}
	return best
}

// IDMatch is a fuzzy candidate for an entry ID.
type IDMatch struct {
	ID    ID
	Score int
}

// SuggestIDs returns up to limit entries matching query by ID or title, best first.
func (l *Library) SuggestIDs(query string, limit int) []IDMatch {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	qNorm := stripNonAlnum(q)
	l.load()

	var matches []IDMatch
	for i := range l.recs {
		r := &l.recs[i]
		sc := scoreID(q, qNorm, strings.ToLower(r.ID), strings.ToLower(r.Title))
		if sc > 0 {
			matches = append(matches, IDMatch{ID: ID(r.ID), Score: sc})
		}
	}
	slices.SortFunc(matches, func(a, b IDMatch) int {
		if a.Score != b.Score {
			return cmp.Compare(b.Score, a.Score)
		}
		if len(a.ID) != len(b.ID) {
			return cmp.Compare(len(a.ID), len(b.ID))
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
	if limit > 0 && len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

func scoreID(q, qNorm, id, title string) int {
	if id == q {
		return 1000
	}
	// Exact suffix after a dash, e.g. "grilling" -> "matt-grilling" or "domain-modeling" -> "matt-domain-modeling".
	if strings.HasSuffix(id, "-"+q) {
		return 900
	}
	idNorm := stripNonAlnum(id)
	if qNorm != "" && idNorm == qNorm {
		return 880
	}
	if strings.HasPrefix(id, q) {
		return 820
	}
	if strings.Contains(id, q) {
		return 750
	}
	if qNorm != "" && len(qNorm) >= 3 && strings.Contains(idNorm, qNorm) {
		return 700
	}
	if strings.Contains(title, q) {
		return 600
	}

	// Edit distance against full ID or dash-separated suffix/segments.
	if lim := editLimit(len(q)); lim > 0 {
		best := 0
		if d := damerau(q, id, lim); d <= lim {
			best = max(best, 520-80*(d-1))
		}
		// Check suffixes after each dash (e.g. "domian-modeling" vs "domain-modeling" in "matt-domain-modeling").
		for idx := 0; idx < len(id); idx++ {
			if id[idx] == '-' && idx+1 < len(id) {
				suf := id[idx+1:]
				if d := damerau(q, suf, lim); d <= lim {
					best = max(best, 500-80*(d-1))
				}
			}
		}
		for _, seg := range strings.Split(id, "-") {
			if d := damerau(q, seg, lim); d <= lim {
				best = max(best, 440-80*(d-1))
			}
		}
		if best > 0 {
			return best
		}
	}

	if len(qNorm) >= 3 && isSubseq(qNorm, idNorm) {
		return 250
	}
	return 0
}

// SuggestWord returns the closest words from candidates within edit distance limit.
func SuggestWord(query string, candidates []string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	lim := editLimit(len(q))
	if lim < 1 {
		lim = 1
	}
	type scored struct {
		w string
		d int
	}
	var out []scored
	for _, c := range candidates {
		cl := strings.ToLower(c)
		if strings.HasPrefix(cl, q) {
			out = append(out, scored{c, 0})
			continue
		}
		if d := damerau(q, cl, lim); d <= lim {
			out = append(out, scored{c, d})
		}
	}
	slices.SortFunc(out, func(a, b scored) int {
		if a.d != b.d {
			return cmp.Compare(a.d, b.d)
		}
		return strings.Compare(a.w, b.w)
	})
	res := make([]string, len(out))
	for i, s := range out {
		res[i] = s.w
	}
	return res
}

func editLimit(n int) int {
	switch {
	case n >= 6:
		return 2
	case n >= 3:
		return 1
	default:
		return 0
	}
}

func recordTokens(fields ...string) []string {
	var out []string
	for _, f := range fields {
		for _, tok := range strings.FieldsFunc(f, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
		}) {
			if len(tok) >= 2 {
				out = append(out, tok)
			}
		}
	}
	return out
}

func stripNonAlnum(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isSubseq(needle, haystack string) bool {
	if needle == "" {
		return false
	}
	j := 0
	for i := 0; i < len(haystack) && j < len(needle); i++ {
		if haystack[i] == needle[j] {
			j++
		}
	}
	return j == len(needle)
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// damerau computes Optimal String Alignment (Damerau-Levenshtein with adjacent transpositions)
// capped at limit+1 so non-matches bail early.
func damerau(a, b string, limit int) int {
	la, lb := len(a), len(b)
	if absInt(la-lb) > limit {
		return limit + 1
	}
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev2 := make([]int, lb+1)
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		rowMin := curr[0]
		for j := 1; j <= lb; j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			v := min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > limit {
			return limit + 1
		}
		prev2, prev, curr = prev, curr, prev2
	}
	return prev[lb]
}

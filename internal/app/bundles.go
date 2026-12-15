package app

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mysterion/internal/library"
	"mysterion/internal/source"
)

// Bundle is an offloaded folder-backed skill in the Mysterion skills directory
// ($MYSTERION_SKILLS or $XDG_DATA_HOME/mysterion/skills/<id>/SKILL.md).
// Unlike single-file library entries, a bundle preserves companion scripts, references,
// and assets in its folder and exposes Dir so agents can run or read them directly.
type Bundle struct {
	ID      library.ID `json:"id"`
	Title   string     `json:"title"`
	Summary string     `json:"summary"`
	Dir     string     `json:"dir"`
	Path    string     `json:"path"`
	Files   []string   `json:"files,omitempty"`
	Body    string     `json:"body,omitempty"`
}

// BundlesDir resolves $MYSTERION_SKILLS, else $XDG_DATA_HOME/mysterion/skills.
func BundlesDir() (string, error) {
	if d := os.Getenv("MYSTERION_SKILLS"); d != "" {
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
	return filepath.Join(base, "mysterion", "skills"), nil
}

type bundleCache struct {
	Version   int      `json:"version"`
	Dir       string   `json:"dir"`
	DirMod    int64    `json:"dir_mod"`
	Count     int      `json:"count"`
	MaxMod    int64    `json:"max_mod"`
	TotalSize int64    `json:"total_size"`
	Bundles   []Bundle `json:"bundles"`
}

const bundleCacheVersion = 2

func bundleCachePath(dir string) (string, bool) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	h := sha256.Sum256([]byte(abs))
	return filepath.Join(cache, "mysterion", "bundles-"+hex.EncodeToString(h[:8])+".json"), true
}

// Bundles returns all offloaded folder-backed skills (metadata only, cached for <1ms loads).
func (a *App) Bundles() ([]Bundle, error) {
	dir, err := BundlesDir()
	if err != nil {
		return nil, err
	}
	return LoadBundles(dir)
}

// LoadBundles reads all skill bundles from dir, using a cache keyed on dir mtime and entry count.
func LoadBundles(dir string) ([]Bundle, error) {
	fi, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	dirMod := fi.ModTime().UnixNano()
	var maxMod, totalSize int64
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if sfi, serr := os.Stat(filepath.Join(dir, name, "SKILL.md")); serr == nil {
			if m := sfi.ModTime().UnixNano(); m > maxMod {
				maxMod = m
			}
			totalSize += sfi.Size()
		}
	}
	if cp, ok := bundleCachePath(dir); ok {
		if raw, err := os.ReadFile(cp); err == nil {
			var c bundleCache
			if json.Unmarshal(raw, &c) == nil && c.Version == bundleCacheVersion && c.Dir == dir &&
				c.DirMod == dirMod && c.Count == len(entries) && c.MaxMod == maxMod && c.TotalSize == totalSize {
				return c.Bundles, nil
			}
		}
	}
	var out []Bundle
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		b, ok := readBundle(filepath.Join(dir, name), false)
		if ok {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b Bundle) int { return cmp.Compare(a.ID, b.ID) })
	if cp, ok := bundleCachePath(dir); ok {
		_ = os.MkdirAll(filepath.Dir(cp), 0o755)
		if data, err := json.Marshal(bundleCache{
			Version:   bundleCacheVersion,
			Dir:       dir,
			DirMod:    dirMod,
			Count:     len(entries),
			MaxMod:    maxMod,
			TotalSize: totalSize,
			Bundles:   out,
		}); err == nil {
			tmp := cp + ".tmp"
			if os.WriteFile(tmp, data, 0o644) == nil {
				_ = os.Rename(tmp, cp)
			}
		}
	}
	return out, nil
}

func readBundle(folder string, withBody bool) (Bundle, bool) {
	realDir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		realDir = folder
	}
	realDir, _ = filepath.Abs(realDir)
	skillPath := filepath.Join(realDir, "SKILL.md")
	data, err := os.ReadFile(skillPath)
	if err != nil {
		return Bundle{}, false
	}
	name := filepath.Base(folder)
	b := Bundle{
		ID:    library.ID(name),
		Title: humanize(name),
		Dir:   realDir,
		Path:  skillPath,
	}
	if r, err := source.Parse(string(data), time.Time{}); err == nil {
		if r.Name != "" {
			b.Title = humanize(r.Name)
		}
		b.Summary = r.Description
		if withBody {
			b.Body = r.Body
		}
	} else if withBody {
		b.Body = string(data)
	}
	b.Files = listCompanionFiles(realDir, 32)
	return b, true
}

func listCompanionFiles(realDir string, capFiles int) []string {
	var files []string
	_ = filepath.WalkDir(realDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == realDir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || name == "__pycache__" || name == "node_modules" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(realDir, p)
		if err != nil || rel == "SKILL.md" {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= capFiles {
			return fs.SkipAll
		}
		return nil
	})
	return files
}

// RenderBody returns the bundle's body, prefixed with its companion folder path when the
// skill ships extra scripts, references, or assets.
func (b Bundle) RenderBody() string {
	body := b.Body
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	if len(b.Files) > 0 {
		return "<!-- skill-dir: " + b.Dir + " -->\n" + body
	}
	return body
}

// GetBundle loads one offloaded skill bundle (with body) by exact ID or unique fuzzy match.
func (a *App) GetBundle(query string) (Bundle, bool, bool) {
	dir, err := BundlesDir()
	if err != nil {
		return Bundle{}, false, false
	}
	// Fast exact check without listing directory.
	q := strings.TrimSpace(query)
	if q != "" && !strings.ContainsAny(q, "/\\") && !strings.HasPrefix(q, ".") {
		if b, ok := readBundle(filepath.Join(dir, q), true); ok {
			return b, false, true
		}
	}
	bundles, err := LoadBundles(dir)
	if err != nil || len(bundles) == 0 {
		return Bundle{}, false, false
	}
	ql := strings.ToLower(q)
	type cand struct {
		b     Bundle
		score int
	}
	var cands []cand
	for _, b := range bundles {
		id := strings.ToLower(string(b.ID))
		title := strings.ToLower(b.Title)
		sc := 0
		switch {
		case id == ql:
			sc = 1000
		case strings.HasSuffix(id, "-"+ql):
			sc = 900
		case strings.HasPrefix(id, ql):
			sc = 820
		case strings.Contains(id, ql):
			sc = 750
		case strings.Contains(title, ql):
			sc = 600
		}
		if sc > 0 {
			cands = append(cands, cand{b, sc})
		}
	}
	slices.SortFunc(cands, func(x, y cand) int {
		if x.score != y.score {
			return cmp.Compare(y.score, x.score)
		}
		return cmp.Compare(x.b.ID, y.b.ID)
	})
	if len(cands) == 1 || (len(cands) > 1 && cands[0].score >= 850 && cands[0].score > cands[1].score) {
		if full, ok := readBundle(filepath.Join(dir, string(cands[0].b.ID)), true); ok {
			return full, true, true
		}
	}
	return Bundle{}, false, false
}

// SearchBundles finds offloaded bundles matching query (exact substring first, then fuzzy).
func (a *App) SearchBundles(query string) []Bundle {
	bundles, err := a.Bundles()
	if err != nil || len(bundles) == 0 {
		return nil
	}
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return bundles
	}
	type hit struct {
		b     Bundle
		score int
	}
	var hits []hit
	for _, b := range bundles {
		id := strings.ToLower(string(b.ID))
		title := strings.ToLower(b.Title)
		sum := strings.ToLower(b.Summary)
		sc := 0
		ok := true
		for _, w := range words {
			switch {
			case id == w:
				sc += 14
			case containsWordOrSlug(id, w):
				sc += 10
			case containsWordOrSlug(title, w):
				sc += 8
			case containsWordOrSlug(sum, w):
				sc += 6
			case strings.Contains(id, w):
				sc += 4
			case strings.Contains(title, w):
				sc += 3
			case strings.Contains(sum, w):
				sc += 2
			default:
				ok = false
			}
		}
		if ok {
			hits = append(hits, hit{b, sc})
		}
	}
	if len(hits) == 0 {
		// Fuzzy fallback: match IDs with SuggestWord on segments / full ID.
		names := make([]string, len(bundles))
		byName := make(map[string]Bundle, len(bundles))
		for i, b := range bundles {
			names[i] = string(b.ID)
			byName[string(b.ID)] = b
		}
		for _, n := range library.SuggestWord(strings.Join(words, "-"), names) {
			hits = append(hits, hit{byName[n], 1})
		}
	}
	slices.SortFunc(hits, func(x, y hit) int {
		if x.score != y.score {
			return cmp.Compare(y.score, x.score)
		}
		return cmp.Compare(x.b.ID, y.b.ID)
	})
	out := make([]Bundle, len(hits))
	for i, h := range hits {
		out[i] = h.b
	}
	return out
}

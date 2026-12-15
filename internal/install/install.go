// Package install turns an entry into an agent skill folder and takes it back out.
package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"mysterion/internal/library"
)

// DefaultDir is the saved/offloaded skills folder used when --dir is not given
// ($MYSTERION_SKILLS or $XDG_DATA_HOME/mysterion/skills).
func DefaultDir() (string, error) {
	if d := os.Getenv("MYSTERION_SKILLS"); d != "" {
		return d, nil
	}
	if base := os.Getenv("XDG_DATA_HOME"); base != "" {
		return filepath.Join(base, "mysterion", "skills"), nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".local", "share", "mysterion", "skills"), nil
}

func marker(id library.ID) string { return "  mysterion-id: " + string(id) + "\n" }

// SkillFile is the SKILL.md mysterion writes. The metadata marker lets remove prove
// the folder is its own before deleting anything.
func SkillFile(e library.Entry) []byte {
	var b strings.Builder
	b.WriteString("---\nname: " + string(e.ID) + "\n")
	b.WriteString("description: " + strconv.Quote(e.Summary) + "\n")
	b.WriteString("metadata:\n" + marker(e.ID))
	if e.Source != "" {
		b.WriteString("  source: " + strconv.Quote(e.Source) + "\n")
	}
	b.WriteString("  text_hash: " + library.TextHash(e.Body) + "\n---\n\n")
	if !strings.HasPrefix(strings.TrimLeft(e.Body, "\n"), "# ") {
		b.WriteString("# " + e.Title + "\n\n")
	}
	b.WriteString(strings.Trim(e.Body, "\n") + "\n")
	return []byte(b.String())
}

var (
	ErrLinkOnly   = errors.New("link-only entry: no licence lets Mysterion keep its text; install it from the source")
	ErrNeedsFiles = errors.New("this skill uses other files from its folder, which Mysterion does not copy; install it from the source")
	ErrNotOurs    = errors.New("folder exists and was not written by mysterion")
)

// Result of a successful install.
type Result struct {
	Path        string
	CreatedRoot string // the highest folder mysterion had to create for dir, or ""
}

// Install writes <dir>/<id>/SKILL.md, plus LICENSE.txt when the source licence asks for its
// text to travel with copies. Reinstalling over its own folder is allowed. The installed copy
// records the text_hash it was made from and never changes on its own.
func Install(e library.Entry, dir string, licenseText []byte) (Result, error) {
	if e.IsLinkOnly() {
		return Result{}, ErrLinkOnly
	}
	if e.NeedsFiles {
		return Result{}, ErrNeedsFiles
	}
	target := filepath.Join(dir, string(e.ID))
	if _, err := os.Stat(target); err == nil {
		if !isOurs(target, e.ID) {
			return Result{}, ErrNotOurs
		}
	}
	created := ""
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); !errors.Is(err, fs.ErrNotExist) || filepath.Dir(d) == d {
			break
		}
		created = d
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), SkillFile(e), 0o644); err != nil {
		return Result{}, err
	}
	if len(licenseText) > 0 {
		if err := os.WriteFile(filepath.Join(target, "LICENSE.txt"), licenseText, 0o644); err != nil {
			return Result{}, err
		}
	}
	return Result{Path: target, CreatedRoot: created}, nil
}

// Wrote reports whether a SKILL.md is one Mysterion wrote (it carries the mysterion-id marker).
func Wrote(skillMD []byte) bool {
	return strings.Contains(string(skillMD), "\nmetadata:\n  mysterion-id: ")
}

func isOurs(folder string, id library.ID) bool {
	data, err := os.ReadFile(filepath.Join(folder, "SKILL.md"))
	return err == nil && strings.Contains(string(data), "\nmetadata:\n"+marker(id))
}

// Remove deletes a folder mysterion installed, then the empty folders above it up to
// createdRoot, the highest one mysterion created. A folder already gone is fine.
func Remove(id library.ID, folder string, createdRoot string) error {
	if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if !isOurs(folder, id) {
		return ErrNotOurs
	}
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if createdRoot == "" {
		return nil
	}
	for d := filepath.Dir(folder); strings.HasPrefix(d, createdRoot); d = filepath.Dir(d) {
		if os.Remove(d) != nil || d == createdRoot { // Remove only succeeds on an empty folder
			break
		}
	}
	return nil
}

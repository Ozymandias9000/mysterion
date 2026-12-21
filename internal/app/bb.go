package app

import (
	"os"
	"path/filepath"
	"strings"

	"mysterion/internal/library"
)

// BBSkillsDir is BB's user skills root (~/.bb/skills, or under BB_DATA_DIR). Skills linked
// there appear in BB immediately.
func BBSkillsDir() string {
	if d := os.Getenv("MYSTERION_BB_SKILLS"); d != "" {
		return d
	}
	if d := os.Getenv("BB_DATA_DIR"); d != "" {
		return filepath.Join(d, "skills")
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, ".bb", "skills")
}

// linkBBSkill exposes an installed skill folder to BB with a symlink. A file BB already
// holds under that name is left alone, so another tool's skill is never replaced.
func linkBBSkill(id library.ID, folder string) error {
	root := BBSkillsDir()
	if root == "" {
		return nil
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	link := filepath.Join(root, string(id))
	if fi, err := os.Lstat(link); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		old, err := os.Readlink(link)
		if err != nil {
			return err
		}
		if old == abs {
			return nil
		}
		if !strings.Contains(filepath.ToSlash(old), "/mysterion/skills/") {
			return nil
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	}
	return os.Symlink(abs, link)
}

// unlinkBBSkill removes BB's link when it points at the folder being removed.
func unlinkBBSkill(id library.ID, folder string) error {
	root := BBSkillsDir()
	if root == "" {
		return nil
	}
	link := filepath.Join(root, string(id))
	fi, err := os.Lstat(link)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	old, err := os.Readlink(link)
	if err != nil {
		return err
	}
	abs, _ := filepath.Abs(folder)
	if old != abs && old != folder {
		return nil
	}
	return os.Remove(link)
}

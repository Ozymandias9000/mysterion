package library

import (
	"encoding/json"
	"strings"

	"mysterion/prompts"
)

// Category is one of a fixed list (prompts/categories.json, at most 12).
type Category string

type CategoryInfo struct {
	ID    Category `json:"id"`
	Name  string   `json:"name"`
	Blurb string   `json:"blurb"`
}

var categories = mustCategories()

func mustCategories() []CategoryInfo {
	var c []CategoryInfo
	if err := json.Unmarshal(prompts.CategoriesJSON, &c); err != nil || len(c) == 0 || len(c) > 12 {
		panic("prompts/categories.json must list 1 to 12 categories")
	}
	return c
}

// Categories returns the fixed list in display order.
func Categories() []CategoryInfo { return categories }

// ParseCategory turns user or file input into a Category, or reports false.
func ParseCategory(s string) (Category, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, c := range categories {
		if string(c.ID) == s {
			return c.ID, true
		}
	}
	return "", false
}

// CategoryIDs lists the ids, for error messages and help.
func CategoryIDs() []string {
	out := make([]string, len(categories))
	for i, c := range categories {
		out[i] = string(c.ID)
	}
	return out
}

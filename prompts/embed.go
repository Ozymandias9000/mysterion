// Package prompts embeds the seed library and the fixed category list, so a fresh
// install has something to read. categories.json is the one source of the list for
// the CLI, the terminal UI and the web build.
package prompts

import "embed"

//go:embed *.md licenses
var FS embed.FS

//go:embed categories.json
var CategoriesJSON []byte

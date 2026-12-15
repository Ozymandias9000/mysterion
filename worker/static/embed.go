// Package static is the page's assets, built into the mysterion binary so `mysterion web`
// serves the same page as the public site with one binary and no network.
package static

import "embed"

//go:embed base.css theme.css render.js markdown.js local.js vendor/marked.esm.js fonts/*.woff2
var FS embed.FS

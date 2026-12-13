// Package blueprints embeds the official game templates.
package blueprints

import "embed"

//go:embed *.yaml
var FS embed.FS

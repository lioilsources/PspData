// Package web embeds the built SvelteKit site (npm run build → build/).
package web

import "embed"

//go:embed all:build
var Build embed.FS

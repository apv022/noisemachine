// Package web embeds the browser UI (vanilla HTML/CSS/JS, no build step).
package web

import (
	"embed"
	"io/fs"
)

//go:embed index.html static vendor
var files embed.FS

// FS returns the UI files with index.html at the root.
func FS() fs.FS { return files }

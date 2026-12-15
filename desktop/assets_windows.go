//go:build windows

package main

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend_dist
var embeddedFrontend embed.FS

func frontendAssets() fs.FS {
	sub, err := fs.Sub(embeddedFrontend, "frontend_dist")
	if err != nil {
		return embeddedFrontend
	}
	return sub
}

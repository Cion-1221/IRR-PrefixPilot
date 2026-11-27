// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

// DistFS returns the embedded `web/dist` filesystem for single-binary SPA serving.
func DistFS() (fs.FS, error) {
	return fs.Sub(embeddedDist, "dist")
}

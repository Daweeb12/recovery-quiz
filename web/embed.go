package web

import (
	"embed"
	"io/fs"
)

//go:embed dist/*
var distFiles embed.FS

// DistFS returns the embedded production frontend assets rooted at web/dist.
func DistFS() (fs.FS, error) {
	return fs.Sub(distFiles, "dist")
}

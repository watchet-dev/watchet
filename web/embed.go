// Package web exposes the embedded SPA build.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:build
var files embed.FS

// Build is the filesystem rooted at the embedded build directory.
var Build fs.FS = buildFS()

func buildFS() fs.FS {
	build, err := fs.Sub(files, "build")
	if err != nil {
		panic(err)
	}
	return build
}

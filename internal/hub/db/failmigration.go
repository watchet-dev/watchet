//go:build failmigration

package db

import (
	"io/fs"
	"testing/fstest"
)

func withFailMigration(source fs.FS) fs.FS {
	files := fstest.MapFS{
		"9999_fail.sql": {Data: []byte("-- +goose Up\nCREATE TABLE broken_fixture (id INTEGER);\nINSERT INTO nonexistent_fixture VALUES (1);\n")},
	}
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		data, err := fs.ReadFile(source, entry.Name())
		if err != nil {
			panic(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: data}
	}
	return files
}

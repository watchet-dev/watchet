//go:build !failmigration

package db

import "io/fs"

func withFailMigration(source fs.FS) fs.FS { return source }

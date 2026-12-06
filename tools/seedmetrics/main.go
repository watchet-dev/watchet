//go:build seedmetrics

// Command seedmetrics prepares a stopped test hub for the S3-4 chart benchmark.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/hostmetrics"
)

func main() {
	dir := flag.String("data-dir", "", "Data directory of a stopped disposable hub")
	workspace := flag.String("workspace", "", "ID of an existing test workspace")
	flag.Parse()
	if err := run(*dir, *workspace); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir, workspace string) (err error) {
	if dir == "" || workspace == "" {
		return errors.New("--data-dir and --workspace are required")
	}
	path := filepath.Join(dir, "watchet.db")
	if _, err := os.Stat(path); err != nil {
		return err
	}
	lock, err := db.LockDataDir(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	c := clock.Real()
	ctx := context.Background()
	d, err := db.Open(ctx, db.Options{Path: path, Clock: c})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Close(ctx)) }()
	return hostmetrics.SeedRetention(ctx, d, workspace, c.Now(), func(id string) { fmt.Println(id) })
}

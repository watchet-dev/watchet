//go:build !agenttest

package main

import (
	"context"
	"os"

	"github.com/watchet-dev/watchet/internal/agent/enroll"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/clock"
)

func registerFeatures(*conn.Client, *agentcmd.Registry) error { return nil }

func backupDocker() *docker.Client { return docker.New(nil, "", clock.Real(), nil) }

func backupOptions() backup.Options {
	return backup.Options{Restic: backup.DefaultRestic, Etc: backup.DefaultEtcDir, Cache: backup.DefaultCacheDir}
}

func setupTestMode() bool { return false }

func metricsSources(c clock.Clock) (metrics.Source, metrics.DockerSource) {
	root := os.DirFS("/")
	return metrics.NewCollector(root, c, nil, nil), docker.New(root, "", c, nil)
}

func runEnrollment(ctx context.Context, hub, code, caFile, dir string) error {
	return enroll.Run(ctx, hub, code, caFile, dir)
}

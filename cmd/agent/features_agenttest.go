//go:build agenttest

package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/enroll"
	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/agent/spool"
	"github.com/watchet-dev/watchet/internal/clock"
)

func registerFeatures(client *conn.Client, registry *agentcmd.Registry) error {
	if err := client.Modules.Register(module.Module{Name: "test", ApplyConfig: func(raw json.RawMessage) error {
		var args struct{ File string }
		if json.Unmarshal(raw, &args) != nil || args.File == "" {
			return agentcmd.BadArgs("test config requires file")
		}
		return spool.WriteAtomic(args.File, raw, time.Time{})
	}}); err != nil {
		return err
	}
	if err := registry.Register("test.sleep", agentcmd.Spec{Recovery: agentcmd.Rerun, Run: func(ctx context.Context, raw json.RawMessage, progress func(any)) (any, error) {
		var args struct{ S int }
		if json.Unmarshal(raw, &args) != nil || args.S < 1 || args.S > 86400 {
			return nil, agentcmd.BadArgs("expected s between 1 and 86400")
		}
		for n := 1; n <= args.S; n++ {
			if err := client.Clock.Sleep(ctx, time.Second); err != nil {
				return nil, err
			}
			progress(map[string]int{"elapsed_s": n})
		}
		return struct{}{}, nil
	}}); err != nil {
		return err
	}
	return registry.Register("test.once", agentcmd.Spec{Recovery: agentcmd.Fail, Run: once})
}

func backupDocker() *docker.Client {
	return docker.New(nil, os.Getenv("WATCHET_TEST_DOCKER_SOCKET"), clock.Real(), nil)
}

func backupOptions() backup.Options {
	restic, etc, cache := os.Getenv("WATCHET_AGENT_RESTIC"), os.Getenv("WATCHET_AGENT_ETC"), os.Getenv("WATCHET_AGENT_CACHE")
	if restic == "" {
		restic = backup.DefaultRestic
	}
	if etc == "" {
		etc = backup.DefaultEtcDir
	}
	if cache == "" {
		cache = backup.DefaultCacheDir
	}
	return backup.Options{Restic: restic, Etc: etc, Cache: cache, Databases: os.Getenv("WATCHET_AGENT_DATABASES")}
}

func setupTestMode() bool { return os.Getenv("WATCHET_AGENT_ETC") != "" }

func once(ctx context.Context, raw json.RawMessage, _ func(any)) (any, error) {
	var args struct{ File string }
	if json.Unmarshal(raw, &args) != nil || args.File == "" {
		return nil, agentcmd.BadArgs("expected file")
	}
	file, err := os.OpenFile(args.File, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.WriteString("started\n"); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func metricsSources(c clock.Clock) (metrics.Source, metrics.DockerSource) {
	root := os.DirFS("/")
	if path := os.Getenv("WATCHET_TEST_METRICS_ROOT"); path != "" {
		root = os.DirFS(path)
	}
	containers := docker.New(root, os.Getenv("WATCHET_TEST_DOCKER_SOCKET"), c, nil)
	path := os.Getenv("WATCHET_TEST_STATFS")
	if path == "" {
		return metrics.NewCollector(root, c, nil, nil), containers
	}
	source := &testMetricsSource{path: path}
	source.collector = metrics.NewCollector(root, c, nil, source)
	return source, containers
}

type testMetricsSource struct {
	path      string
	collector *metrics.Collector
	mounts    atomic.Pointer[map[string]metrics.DiskStats]
}

func (s *testMetricsSource) Read(ctx context.Context, ts int64, disks bool, filters metrics.Filters) metrics.Sample {
	if disks {
		var mounts map[string]metrics.DiskStats
		if raw, err := os.ReadFile(s.path); err == nil {
			if json.Unmarshal(raw, &mounts) != nil {
				mounts = nil
			}
		}
		s.mounts.Store(&mounts)
	}
	return s.collector.Read(ctx, ts, disks, filters)
}

func (s *testMetricsSource) StatFS(mount string) (metrics.DiskStats, error) {
	if mounts := s.mounts.Load(); mounts != nil {
		if stat, ok := (*mounts)[mount]; ok {
			return stat, nil
		}
	}
	return metrics.DiskStats{}, fs.ErrNotExist
}

func runEnrollment(ctx context.Context, hub, code, caFile, dir string) error {
	if dir != enroll.DefaultDir && os.Getenv("WATCHET_TEST_ENROLL") == "1" {
		return enroll.RunFixture(ctx, hub, code, caFile, dir)
	}
	return enroll.Run(ctx, hub, code, caFile, dir)
}

package main

import (
	"os"
	"path/filepath"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/config"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/agent/spool"
)

func registerMetrics(client *conn.Client, cfg config.Config) error {
	source, containers := metricsSources(client.Clock)
	path := filepath.Join(cfg.DataDir, "metrics.json")
	return client.Modules.Register(metrics.NewModule(metrics.Options{
		Clock: client.Clock, Buffer: cfg.Buffer, Cores: client.Hello.Host.Cores,
		Source: source, Docker: containers,
		Load: func() ([]byte, error) { return os.ReadFile(path) },
		Save: func(raw []byte) error { return spool.WriteAtomic(path, raw, time.Time{}) },
	}))
}

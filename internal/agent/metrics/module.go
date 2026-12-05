package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
)

type Source interface {
	Read(context.Context, int64, bool, Filters) Sample
}

type DockerSource interface {
	Read(context.Context, int) (docker.Observation, []docker.Container)
}

type Options struct {
	Clock  clock.Clock
	Log    *slog.Logger
	Buffer time.Duration
	Cores  int
	Source Source
	Docker DockerSource
	Load   func() ([]byte, error)
	Save   func([]byte) error
}

// NewModule constructs the metrics module. The caller owns the data directory.
func NewModule(opts Options) module.Module {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.Buffer == 0 {
		opts.Buffer = time.Hour
	}
	var mu sync.Mutex
	cfg := DefaultConfig()
	return module.Module{
		Name: "metrics",
		ApplyConfig: func(raw json.RawMessage) error {
			next, err := parseConfig(raw)
			if err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			if opts.Save != nil {
				if err := opts.Save(raw); err != nil {
					return err
				}
			}
			cfg = next
			return nil
		},
		Start: func(ctx context.Context, sender module.Sender) error {
			mu.Lock()
			if opts.Load != nil {
				raw, err := opts.Load()
				if err == nil {
					var persisted Config
					persisted, err = parseConfig(raw)
					if err == nil {
						cfg = persisted
					}
				}
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					opts.Log.Warn("using default metrics configuration", "error", err)
				}
			}
			s := newSampler(opts, cfg, sender)
			mu.Unlock()
			go s.run(ctx, func() Config {
				mu.Lock()
				defer mu.Unlock()
				return cfg.effective()
			})
			return nil
		},
	}
}

package gateway

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type finalRetry struct {
	final         hubResult
	previousState string
	sentMS        int64
}

func commandFailure(peer Peer, c commandRow, reason string) hubResult {
	return hubResult{
		result: CommandResult{ID: c.ID, Name: c.Name, State: "failed", Error: reason},
		peer:   peer,
	}
}

func (g *Gateway) runResultHandler(ctx context.Context, tx *db.Tx, final hubResult) error {
	if handler := g.results[final.result.Name]; handler != nil {
		return handler(transactionContext(ctx, tx), tx, final.peer, final.result)
	}
	return nil
}

func (g *Gateway) runResultHandlers(ctx context.Context, tx *db.Tx, results []hubResult) error {
	for _, final := range results {
		if err := g.runResultHandler(ctx, tx, final); err != nil {
			return err
		}
	}
	return nil
}

func (g *Gateway) finishOnStart(ctx context.Context) error {
	var retry []hubResult
	err := g.db.Write(ctx, func(tx *db.Tx) error {
		results, err := failPendingOnStart(ctx, tx)
		if err != nil {
			return err
		}
		if err := g.runResultHandlers(ctx, tx, results); err != nil {
			retry = results
			return err
		}
		return nil
	})
	if err != nil && len(retry) != 0 {
		g.mu.Lock()
		for _, final := range retry {
			g.finalRetries[final.result.ID] = finalRetry{final: final, previousState: "pending"}
		}
		g.mu.Unlock()
		g.log.WarnContext(ctx, "startup command result will be retried", "error", err)
		return nil
	}
	return err
}

func (g *Gateway) finishHubCommand(ctx context.Context, retry finalRetry) error {
	final := retry.final
	var changed bool
	err := g.db.WriteLow(ctx, func(tx *db.Tx) error {
		var err error
		changed, err = retryFinal(ctx, tx, final, retry.previousState, retry.sentMS)
		if err != nil || !changed {
			return err
		}
		return g.runResultHandler(ctx, tx, final)
	})
	g.mu.Lock()
	if err != nil {
		g.finalRetries[final.result.ID] = retry
	} else {
		delete(g.finalRetries, final.result.ID)
	}
	g.mu.Unlock()
	if err == nil && changed {
		g.wake(final.result)
	}
	return err
}

func (g *Gateway) retryHubCommands(ctx context.Context) string {
	g.mu.Lock()
	retries := maps.Clone(g.finalRetries)
	g.mu.Unlock()
	for id, retry := range retries {
		if err := g.finishHubCommand(ctx, retry); err != nil && ctx.Err() == nil {
			g.log.WarnContext(ctx, "agent command result retry failed", "command_id", id, "error", err)
		}
	}
	g.mu.Lock()
	active := slices.Collect(maps.Keys(g.finalRetries))
	g.mu.Unlock()
	if len(active) == 0 {
		return "[]"
	}
	data, _ := json.Marshal(active) // a slice of command IDs is always encodable
	return string(data)
}

package alerting

import (
	"context"
	"fmt"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// RuleView is the rule an event would select, or the registered defaults during seeding.
type RuleView struct {
	ID        string
	Threshold float64
	DurationS int
	Enabled   bool
	Override  bool
}

// EffectiveRules reads the matching rules for one source without modifying them.
func (e *Engine) EffectiveRules(ctx context.Context, q db.Querier, workspaceID, sourceType, sourceID string, kinds []string) (map[string]RuleView, error) {
	result := make(map[string]RuleView, len(kinds))
	for _, name := range kinds {
		kind, ok := e.Kind(name)
		if !ok || kind.SourceType != sourceType {
			return nil, fmt.Errorf("unregistered rule kind %q for %q", name, sourceType)
		}
		result[name] = RuleView{Threshold: kind.Threshold, DurationS: kind.DurationS, Enabled: kind.DefaultOn}
	}
	if len(result) != 0 {
		if err := readEffectiveRules(ctx, q, workspaceID, sourceType, sourceID, kinds, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

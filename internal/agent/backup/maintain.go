package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
)

type Keep struct {
	Last    int `json:"last"`
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
}

type Policy struct {
	Source string `json:"source"`
	Keep   Keep   `json:"keep"`
}

type MaintainArgs struct {
	Policies       []Policy `json:"policies"`
	KeepWithinDays int      `json:"keep_within_days"`
	CheckSubsetPct int      `json:"check_subset_pct"`
}

type MaintainResult struct {
	OK          bool   `json:"ok"`
	Forgotten   int    `json:"forgotten"`
	PrunedBytes int64  `json:"pruned_bytes"`
	CheckOK     *bool  `json:"check_ok"`
	CheckError  string `json:"check_error"`
	Error       string `json:"error"`
	LogTail     string `json:"log_tail"`
}

type maintenanceProgress struct {
	State string `json:"state"`
	Step  string `json:"step"`
}

func (e *Engine) maintain(parent context.Context, raw json.RawMessage, emit func(any)) (result MaintainResult) {
	ctx, cancel := e.deadline(parent)
	defer cancel()
	var args MaintainArgs
	if json.Unmarshal(raw, &args) != nil || !args.valid() {
		return MaintainResult{Error: "invalid maintenance arguments"}
	}
	if issue := e.waitReady(ctx); issue != "" {
		return MaintainResult{Error: issue}
	}
	password, err := e.repositoryPassword()
	if err != nil {
		return MaintainResult{Error: "repository password file missing"}
	}
	log := newSecretTail(e.options.AgentToken, password)
	defer func() { result.LogTail = log.String() }()
	env := e.environment()
	var step atomic.Value
	step.Store("unlock")
	defer e.progress(ctx, emit, func() any { return maintenanceProgress{State: "running", Step: step.Load().(string)} })()
	if unlock := e.restic(ctx, env, log, nil, "unlock"); unlock.failure != "" {
		logStep(log, "unlock", unlock.failure)
	}
	var cannotOpen bool
	for _, policy := range args.Policies {
		if ctx.Err() != nil || cannotOpen {
			break
		}
		step.Store("forget")
		forgotten, unavailable, issue := e.forget(ctx, env, log, policy, args.KeepWithinDays)
		cannotOpen = unavailable
		result.Forgotten += forgotten
		if result.Error == "" && issue != "" {
			result.Error = "forget: " + issue
		}
	}
	if ctx.Err() == nil && result.Error == "" {
		step.Store("prune")
		prune := e.restic(ctx, env, log, nil, "prune")
		cannotOpen = prune.code == 10 || prune.code == 12
		switch {
		case prune.stderrErr.deleteRefused || prune.stdoutErr.deleteRefused:
			result.Error = "prune: deletes refused by hub"
		case prune.failure != "":
			result.Error = "prune: " + prune.failure
		default:
			result.PrunedBytes = prune.prunedBytes
		}
	}
	if ctx.Err() == nil && !cannotOpen {
		step.Store("check")
		check := e.restic(ctx, env, log, nil, "check", fmt.Sprintf("--read-data-subset=%d%%", args.CheckSubsetPct))
		ok := check.failure == ""
		result.CheckOK, result.CheckError = &ok, check.failure
		if result.Error == "" && !ok {
			result.Error = "check: " + check.failure
		}
	}
	if ctx.Err() != nil {
		result.Error = "timeout"
	}
	result.OK = result.Error == ""
	return result
}

func (a MaintainArgs) valid() bool {
	if a.KeepWithinDays < 1 || a.CheckSubsetPct < 1 || a.CheckSubsetPct > 100 {
		return false
	}
	for _, policy := range a.Policies {
		if !sourceName.MatchString(policy.Source) || min(policy.Keep.Last, policy.Keep.Daily, policy.Keep.Weekly, policy.Keep.Monthly) < 0 {
			return false
		}
	}
	return true
}

func (e *Engine) forget(ctx context.Context, env []string, log *secretTail, policy Policy, days int) (int, bool, string) {
	tag := "watchet-src:" + policy.Source
	argv := []string{"forget", "--tag", tag, "--group-by", "host"}
	for _, option := range []struct {
		name  string
		count int
	}{{"last", policy.Keep.Last}, {"daily", policy.Keep.Daily}, {"weekly", policy.Keep.Weekly}, {"monthly", policy.Keep.Monthly}} {
		if option.count > 0 {
			argv = append(argv, "--keep-"+option.name, strconv.Itoa(option.count))
		}
	}
	argv = append(argv, "--keep-within", strconv.Itoa(days)+"d", "--json")
	removed := make(map[string]int)
	forget, decodeErr := e.resticArray(ctx, env, log, func(d *resticJSON) error { return d.forgottenGroup(removed) }, argv...)
	if forget.failure != "" {
		return 0, forget.code == 10 || forget.code == 12, forget.failure
	}
	if decodeErr != nil {
		return 0, false, "invalid restic forget response"
	}
	var issue string
	list, decodeErr := e.resticArray(ctx, env, log, func(d *resticJSON) error {
		snapshot, err := d.snapshot()
		if err == nil && removed[snapshot.ID] > 0 {
			issue = "deletes refused by hub"
			delete(removed, snapshot.ID)
		}
		return err
	}, "snapshots", "--json", "--tag", tag)
	if list.failure != "" {
		return 0, list.code == 10 || list.code == 12, list.failure
	}
	if decodeErr != nil {
		return 0, false, "invalid restic snapshots response"
	}
	var forgotten int
	for _, count := range removed {
		forgotten += count
	}
	return forgotten, false, issue
}

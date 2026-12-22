package backup

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/cmd"
)

type Snapshot struct {
	ID      string `json:"id"`
	ShortID string `json:"short_id"`
	Time    int64  `json:"time"`
	Size    int64  `json:"size"`
	File    string `json:"file"`
}

type RunResult struct {
	OK         bool      `json:"ok"`
	Error      string    `json:"error"`
	Snapshot   *Snapshot `json:"snapshot,omitempty"`
	DumpBytes  int64     `json:"dump_bytes"`
	AddedBytes int64     `json:"added_bytes"`
	DurationMS int64     `json:"duration_ms"`
	LogTail    string    `json:"log_tail"`
}

type RunArgs struct {
	RunID  string `json:"run_id"`
	JobID  string `json:"job_id"`
	Source string `json:"source"`
	SlotMS int64  `json:"slot_ms"`
}

type runProgress struct {
	State string `json:"state"`
	Bytes int64  `json:"bytes"`
}

var snapshotID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (e *Engine) run(parent context.Context, raw json.RawMessage, emit func(any)) (result RunResult) {
	started := e.options.Clock.Now()
	defer func() { result.DurationMS = e.options.Clock.Now().Sub(started).Milliseconds() }()
	ctx, cancel := e.deadline(parent)
	defer cancel()
	var args RunArgs
	if json.Unmarshal(raw, &args) != nil || !idPattern.MatchString(args.RunID) || !idPattern.MatchString(args.JobID) || !sourceName.MatchString(args.Source) {
		return RunResult{Error: "invalid backup arguments"}
	}
	if issue := e.waitReady(ctx); issue != "" {
		return RunResult{Error: issue}
	}
	source, ok := e.local.Lookup(args.Source)
	if !ok {
		return RunResult{Error: "source not configured"}
	}
	if source = e.local.recheck(ctx, source); source.Error != "" {
		return RunResult{Error: source.Error}
	}
	password, err := e.repositoryPassword()
	if err != nil {
		return RunResult{Error: "repository password file missing"}
	}
	var bytesDone atomic.Int64
	defer e.progress(ctx, emit, func() any { return runProgress{State: "running", Bytes: bytesDone.Load()} })()
	filename := source.Name + sourceExtension(source.Type)
	env := e.environment()
	log := newSecretTail(e.options.AgentToken, password)
	defer func() { result.LogTail = log.String() }()
	if cmd.Recovered(parent) {
		var snapshot resticSnapshot
		lookup, decodeErr := e.resticArray(ctx, env, log, func(d *resticJSON) error {
			item, err := d.snapshot()
			if err == nil && snapshot.ID == "" {
				snapshot = item
			}
			return err
		}, "snapshots", "--json", "--tag", "watchet-run:"+args.RunID)
		if lookup.failure != "" {
			return RunResult{Error: lookup.failure}
		}
		if decodeErr != nil {
			return RunResult{Error: "invalid restic snapshots response"}
		}
		if snapshot.ID != "" {
			return makeRunResult(snapshot.ID, filename, snapshot.Time, snapshot.Summary)
		}
	}
	plan, err := PrepareDump(source, e.options.Self, e.tempDir())
	if err != nil {
		return RunResult{Error: "cannot prepare database dump"}
	}
	defer plan.Cleanup()
	previousLog := log.String()
	log = newSecretTail(append(plan.secrets, e.options.AgentToken, password)...)
	_, _ = log.Write([]byte(previousLog))
	dump := []string{e.options.Self, "dump-check", "--type", source.Type}
	if source.Type == "sqlite" {
		if err := plan.PrepareSQLite(ctx, e.options.Search, e.baseEnvironment(), log); err != nil {
			if ctx.Err() != nil {
				return RunResult{Error: "timeout"}
			}
			return RunResult{Error: err.Error()}
		}
		dump = append(dump, "--file", plan.Temp)
	} else {
		dump = append(append(dump, "--"), plan.Argv...)
	}
	e.repoMu.RLock()
	server := e.server
	e.repoMu.RUnlock()
	argv := []string{
		"backup", "--stdin-from-command", "--stdin-filename", filename, "--host", server,
		"--tag", "watchet-src:" + source.Name, "--tag", "watchet-run:" + args.RunID, "--",
	}
	backup := e.restic(ctx, append(env, plan.Env...), log, bytesDone.Store, append(argv, dump...)...)
	if backup.failure != "" {
		return RunResult{Error: backup.failure}
	}
	at := backup.summary.BackupStart
	if at.IsZero() {
		at = started
	}
	return makeRunResult(backup.summary.SnapshotID, filename, at, backup.summary)
}

func sourceExtension(sourceType string) string {
	switch sourceType {
	case "postgres":
		return ".dump"
	case "mysql":
		return ".sql"
	default:
		return ".sqlite"
	}
}

type resticSnapshot struct {
	ID      string        `json:"id"`
	Time    time.Time     `json:"time"`
	Paths   []string      `json:"paths"`
	Summary backupSummary `json:"summary"`
}

func makeRunResult(id, filename string, at time.Time, summary backupSummary) RunResult {
	if !snapshotID.MatchString(id) || summary.DumpBytes < 0 || summary.AddedBytes < 0 || at.IsZero() {
		return RunResult{Error: "invalid restic snapshot result"}
	}
	result := RunResult{OK: true, DumpBytes: summary.DumpBytes, AddedBytes: summary.AddedBytes}
	result.Snapshot = &Snapshot{ID: id, ShortID: id[:8], Time: at.Unix(), Size: summary.DumpBytes, File: filepath.Base(filename)}
	return result
}

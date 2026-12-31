package cmd

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/spool"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

const journalLimit = 256

type entry struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	State     string          `json:"state"`
	Result    *proto.Envelope `json:"result"`
	Args      json.RawMessage `json:"args,omitempty"`
	TimeoutS  int             `json:"timeout_s,omitempty"`
	StartedAt int64           `json:"started_at"`
	Sequence  uint64          `json:"sequence"`
	recovered bool
}

// readJournal loads the journal. A damaged file is set aside: without its entry a command the hub sends again runs
// again, but the agent starts (S1-AGT-10).
func (r *Runner) readJournal() error {
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return err
	}
	files, err := os.ReadDir(r.dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		path := filepath.Join(r.dir, file.Name())
		e, err := readEntry(path)
		if err != nil {
			spool.SetAside(path, err)
			continue
		}
		r.entries[e.ID] = e
		r.sequence = max(r.sequence, e.Sequence)
	}
	r.trimJournal()
	return nil
}

func readEntry(path string) (*entry, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var e entry
	if json.Unmarshal(raw, &e) != nil || e.ID+".json" != filepath.Base(path) || !commandID.MatchString(e.ID) ||
		e.State != "started" && e.State != "done" || e.State == "done" && e.Result == nil {
		return nil, errors.New("invalid command journal")
	}
	return &e, nil
}

func (r *Runner) save(e *entry) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	clean, err := redact.JSON(raw)
	if err != nil {
		return err
	}
	if err := spool.WriteAtomic(filepath.Join(r.dir, e.ID+".json"), clean, time.Time{}); err != nil {
		return err
	}
	r.entries[e.ID] = e
	r.trimJournal()
	return nil
}

// trimJournal drops the oldest finished entries. A failure is only logged: the entry just saved is stored and its
// command has to run.
func (r *Runner) trimJournal() {
	if len(r.entries) <= journalLimit {
		return
	}
	entries := make([]*entry, 0, len(r.entries))
	for _, e := range r.entries {
		if e.State == "done" {
			entries = append(entries, e)
		}
	}
	slices.SortFunc(entries, bySequence)
	for _, e := range entries {
		if len(r.entries) <= journalLimit {
			break
		}
		if err := os.Remove(filepath.Join(r.dir, e.ID+".json")); err != nil {
			slog.Warn("cannot remove an old command journal file", "error", err)
			return
		}
		delete(r.entries, e.ID)
	}
	if err := spool.SyncDir(r.dir); err != nil {
		slog.Warn("cannot sync the command journal", "error", err)
	}
}

func bySequence(a, b *entry) int {
	switch {
	case a.Sequence < b.Sequence:
		return -1
	case a.Sequence > b.Sequence:
		return 1
	default:
		return strings.Compare(a.ID, b.ID)
	}
}

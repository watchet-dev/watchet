package cmd

import (
	"encoding/json"
	"errors"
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
		if !file.Type().IsRegular() {
			return errors.New("invalid journal file")
		}
		raw, err := os.ReadFile(filepath.Join(r.dir, file.Name()))
		if err != nil {
			return err
		}
		var e entry
		if json.Unmarshal(raw, &e) != nil || e.ID+".json" != file.Name() ||
			!commandID.MatchString(e.ID) || e.State != "started" && e.State != "done" || e.State == "done" && e.Result == nil {
			return errors.New("invalid command journal")
		}
		r.entries[e.ID] = &e
		r.sequence = max(r.sequence, e.Sequence)
	}
	return r.trimJournal()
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
	return r.trimJournal()
}

func (r *Runner) trimJournal() error {
	if len(r.entries) <= journalLimit {
		return nil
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
			return err
		}
		delete(r.entries, e.ID)
	}
	return spool.SyncDir(r.dir)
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

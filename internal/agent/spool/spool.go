// Package spool persists outbound envelopes until the hub acknowledges them.
package spool

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

const (
	maxEntries = 64
	maxBytes   = 5 << 20
)

type item struct {
	id    string
	size  int64
	order time.Time
}

type Spool struct {
	mu      sync.Mutex
	dir     string
	clock   clock.Clock
	items   []item
	bytes   int64
	last    time.Time
	dropped uint64
}

func Open(root string, c clock.Clock) (*Spool, error) {
	dir := filepath.Join(root, "spool")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	s := &Spool{dir: dir, clock: c}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		if !file.Type().IsRegular() {
			return nil, errors.New("invalid spool file")
		}
		info, err := file.Info()
		if err != nil {
			return nil, err
		}
		id := strings.TrimSuffix(file.Name(), ".json")
		s.items = append(s.items, item{id, info.Size(), info.ModTime()})
		s.bytes += info.Size()
		if info.ModTime().After(s.last) {
			s.last = info.ModTime()
		}
	}
	slices.SortFunc(s.items, func(a, b item) int {
		if cmp := a.order.Compare(b.order); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.id, b.id)
	})
	if err := s.trim(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Spool) Put(e proto.Envelope) error {
	raw, err := proto.Encode(e)
	if err != nil {
		return err
	}
	clean, err := redact.JSON(raw)
	if err != nil {
		return err
	}
	if _, err := proto.Decode(clean); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.items, func(i item) bool { return i.id == e.ID }) {
		return s.trim()
	}
	order := s.clock.Now()
	if !order.After(s.last) {
		order = s.last.Add(time.Nanosecond)
	}
	if err := WriteAtomic(s.path(e.ID), clean, order); err != nil {
		return err
	}
	s.items = append(s.items, item{e.ID, int64(len(clean)), order})
	s.bytes += int64(len(clean))
	s.last = order
	return s.trim()
}

func (s *Spool) Pending() ([]proto.Envelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]proto.Envelope, 0, len(s.items))
	for _, i := range s.items {
		raw, err := os.ReadFile(s.path(i.id))
		if err != nil {
			return nil, err
		}
		e, err := proto.Decode(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Spool) Ack(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, i := range s.items {
		if i.id == id {
			return s.remove(index)
		}
	}
	return nil
}

func (s *Spool) Stats() (entries int, dropped uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items), s.dropped
}

func (s *Spool) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Spool) remove(index int) error {
	i := s.items[index]
	if err := os.Remove(s.path(i.id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.items = slices.Delete(s.items, index, index+1)
	s.bytes -= i.size
	return SyncDir(s.dir)
}

func (s *Spool) trim() error {
	before := s.dropped
	defer func() {
		if n := s.dropped - before; n > 0 {
			slog.Warn("spool entries dropped", "count", n, "spool_dropped", s.dropped)
		}
	}()
	for len(s.items) > maxEntries || s.bytes > maxBytes {
		err := s.remove(0)
		if err != nil {
			return err
		}
		s.dropped++
	}
	return nil
}

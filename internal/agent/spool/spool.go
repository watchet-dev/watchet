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
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() {
			SetAside(filepath.Join(dir, file.Name()), errors.New("not a regular file"))
			s.dropped++
			continue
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
	s.trim()
	return s, nil
}

// Put stores a frame once. A limit it cannot enforce, because an old file does not go away, is logged and does not make
// the stored frame a failure.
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
		s.trim()
		return nil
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
	s.trim()
	return nil
}

// Pending reads the queue, oldest first. One bad file never holds back the others: a damaged one leaves the queue, one
// that cannot be read now stays for the next time (S1-AGT-14).
func (s *Spool) Pending() []proto.Envelope {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]proto.Envelope, 0, len(s.items))
	for _, i := range slices.Clone(s.items) {
		if e, ok := s.read(i.id); ok {
			out = append(out, e)
		}
	}
	return out
}

// Get reads one queued frame.
func (s *Spool) Get(id string) (proto.Envelope, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.items, func(i item) bool { return i.id == id }) {
		return proto.Envelope{}, false
	}
	return s.read(id)
}

func (s *Spool) read(id string) (proto.Envelope, bool) {
	raw, err := os.ReadFile(s.path(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("cannot read a spool file", "id", id, "error", err)
		return proto.Envelope{}, false
	}
	var e proto.Envelope
	if err == nil {
		e, err = proto.Decode(raw)
	}
	if err == nil && e.ID != id {
		err = errors.New("the file holds another message")
	}
	if err == nil {
		return e, true
	}
	SetAside(s.path(id), err)
	s.forget(slices.IndexFunc(s.items, func(i item) bool { return i.id == id }))
	s.dropped++
	return proto.Envelope{}, false
}

// Drop removes a frame the hub will never take and reports whether it was queued.
func (s *Spool) Drop(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := slices.IndexFunc(s.items, func(i item) bool { return i.id == id })
	if index < 0 {
		return false
	}
	if err := s.remove(index); err != nil {
		slog.Warn("cannot remove a spool file", "id", id, "error", err)
		return false
	}
	s.dropped++
	return true
}

// DropOlder removes the frames queued before id that same picks: the newer one says everything they said.
func (s *Spool) DropOlder(id string, same func(proto.Envelope) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range slices.Clone(s.items) {
		if i.id == id {
			return
		}
		if e, ok := s.read(i.id); !ok || !same(e) {
			continue
		}
		index := slices.IndexFunc(s.items, func(queued item) bool { return queued.id == i.id })
		if err := s.remove(index); err != nil {
			slog.Warn("cannot remove a spool file", "id", i.id, "error", err)
		}
	}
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
	s.forget(index)
	return SyncDir(s.dir)
}

func (s *Spool) forget(index int) {
	s.bytes -= s.items[index].size
	s.items = slices.Delete(s.items, index, index+1)
}

func (s *Spool) trim() {
	before := s.dropped
	defer func() {
		if n := s.dropped - before; n > 0 {
			slog.Warn("spool entries dropped", "count", n, "spool_dropped", s.dropped)
		}
	}()
	for len(s.items) > maxEntries || s.bytes > maxBytes {
		if err := s.remove(0); err != nil {
			slog.Warn("cannot remove an old spool file", "error", err)
			return
		}
		s.dropped++
	}
}

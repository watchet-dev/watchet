package hostmetrics

import (
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	// maxTracked bounds the distinct mounts, the distinct sensors and the distinct fans the hub stores for one
	// server (S3-ING-10, S3-ING-12, S25-FAN-2).
	maxTracked = 64
	// trackedReload is how often a server at the cap re-reads its stored names, so pruned ones free their place.
	trackedReload = time.Hour
)

type trackedKind int

const (
	trackedMount trackedKind = iota
	trackedSensor
	trackedFan
)

func (k trackedKind) String() string { return [...]string{"mount", "sensor", "fan"}[k] }

type trackedKey struct {
	kind trackedKind
	id   string
}

// trackedNames caches the mounts, sensors or fans that have minute rows for one server. Write transactions are
// serialized and change it in place, so a later transaction sees every earlier name; a rolled-back
// transaction may leave a name behind, which only counts against the cap until the next reload.
type trackedNames struct {
	names    map[string]bool
	loadedAt time.Time
}

// admitDisks drops the mounts that match mounts_exclude (S3-ING-9) and new mounts past the cap (S3-ING-10).
func (s *Service) admitDisks(tx *db.Tx, scope serverScope, cfg serverConfig, disks []observedDisk) ([]observedDisk, error) {
	if disks == nil {
		return nil, nil
	}
	var exclude []string
	if err := json.Unmarshal([]byte(cfg.mountsExclude), &exclude); err != nil {
		return nil, err
	}
	kept := make([]observedDisk, 0, len(disks))
	for _, disk := range disks {
		if excludedMount(exclude, disk.Mount) {
			continue
		}
		tracked, err := s.track(tx, trackedMount, scope, disk.Mount)
		if err != nil {
			return nil, err
		}
		if tracked {
			kept = append(kept, disk)
		}
	}
	return kept, nil
}

// excludedMount matches like the agent's collector (S3-COL-7): path.Match, or a pattern ending in "/*"
// that is a prefix of the mount point.
func excludedMount(patterns []string, mount string) bool {
	for _, pattern := range patterns {
		match, _ := path.Match(pattern, mount)
		if match || strings.HasSuffix(pattern, "/*") && strings.HasPrefix(mount, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}

func (s *Service) track(tx *db.Tx, kind trackedKind, scope serverScope, name string) (bool, error) {
	s.trackedMu.Lock()
	defer s.trackedMu.Unlock()
	now, key := tx.Now(), trackedKey{kind, scope.id}
	set := s.tracked[key]
	if set == nil || !set.names[name] && len(set.names) >= maxTracked && now.Sub(set.loadedAt) >= trackedReload {
		names, err := readTrackedNames(tx.Context(), tx, kind, scope.id)
		if err != nil {
			return false, err
		}
		set = &trackedNames{names: make(map[string]bool, len(names)), loadedAt: now}
		for _, stored := range names {
			set.names[stored] = true
		}
		s.tracked[key] = set
	}
	if set.names[name] {
		return true, nil
	}
	if len(set.names) >= maxTracked {
		s.warnHourly(kind.String()+"s "+scope.id, "server "+kind.String()+" tracking limit reached", now)
		return false, nil
	}
	set.names[name] = true
	return true, nil
}

func (s *Service) forgetTrackedAfterCommit(tx *db.Tx, id string) {
	tx.AfterCommit(func() {
		s.trackedMu.Lock()
		defer s.trackedMu.Unlock()
		for _, kind := range []trackedKind{trackedMount, trackedSensor, trackedFan} {
			delete(s.tracked, trackedKey{kind, id})
		}
	})
}

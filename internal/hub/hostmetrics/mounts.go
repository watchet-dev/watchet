package hostmetrics

import (
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	// maxTrackedMounts bounds the distinct mount names the hub stores for one server (S3-ING-10).
	maxTrackedMounts = 64
	// mountReload is how often a server at the cap re-reads its stored mounts, so pruned ones free their place.
	mountReload = time.Hour
)

// trackedMounts caches the mount names that have disk minute rows for one server. Write transactions are
// serialized and change it in place, so a later transaction sees every earlier name; a rolled-back
// transaction may leave a name behind, which only counts against the cap until the next reload.
type trackedMounts struct {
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
		tracked, err := s.trackMount(tx, scope, disk.Mount)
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

func (s *Service) trackMount(tx *db.Tx, scope serverScope, mount string) (bool, error) {
	s.mountMu.Lock()
	defer s.mountMu.Unlock()
	now := tx.Now()
	set := s.mounts[scope.id]
	if set == nil || !set.names[mount] && len(set.names) >= maxTrackedMounts && now.Sub(set.loadedAt) >= mountReload {
		names, err := readMountNames(tx.Context(), tx, scope)
		if err != nil {
			return false, err
		}
		set = &trackedMounts{names: make(map[string]bool, len(names)), loadedAt: now}
		for _, name := range names {
			set.names[name] = true
		}
		s.mounts[scope.id] = set
	}
	if set.names[mount] {
		return true, nil
	}
	if len(set.names) >= maxTrackedMounts {
		s.warnHourly("mounts "+scope.id, "server mount tracking limit reached", now)
		return false, nil
	}
	set.names[mount] = true
	return true, nil
}

func (s *Service) forgetMountsAfterCommit(tx *db.Tx, id string) {
	tx.AfterCommit(func() {
		s.mountMu.Lock()
		defer s.mountMu.Unlock()
		delete(s.mounts, id)
	})
}

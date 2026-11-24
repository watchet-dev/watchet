package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// DiskLow reports whether the low-space guard is active.
func (d *DB) DiskLow() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stats.DiskLow
}

// CheckDisk samples free space and reports the guard status for the disk job.
func (d *DB) CheckDisk(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	free, err := d.statfs(filepath.Dir(d.path))
	if err != nil {
		return fmt.Errorf("read free disk space: %w", err)
	}

	minimum := d.minFreeBytes
	d.mu.Lock()
	d.stats.DiskFreeBytes = free
	// Round the 10% reserve up to a whole byte.
	reserve := minimum / 10
	if minimum%10 != 0 {
		reserve++
	}
	low := free < minimum || d.stats.DiskLow && free-minimum < reserve
	d.stats.DiskLow = low
	d.mu.Unlock()
	d.checkWAL(ctx)
	if low {
		if free >= minimum {
			minimum += reserve
		}
		return fmt.Errorf("free %d MB < %d MB", free>>20, minimum>>20)
	}
	return nil
}

func (d *DB) checkWAL(ctx context.Context) {
	size, err := d.walBytes()
	if errors.Is(err, os.ErrNotExist) || err == nil && size <= 256<<20 {
		return
	}
	if err != nil {
		d.log.DebugContext(ctx, "could not read WAL size", "error", err)
		return
	}
	now := d.clock.Now()
	d.mu.Lock()
	warn := !now.Before(d.warnAfter)
	if warn {
		d.warnAfter = now.Add(time.Hour)
	}
	d.mu.Unlock()
	if warn {
		d.log.WarnContext(ctx, "WAL exceeds 256 MiB", "wal_bytes", size)
	}
}

func freeBytes(dir string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	size := stat.Bsize
	if size <= 0 {
		return 0, errors.New("invalid filesystem block size")
	}
	return uint64(size) * stat.Bavail, nil
}

// CheckBackupSpace verifies the current free space against the backup reserve.
func (d *DB) CheckBackupSpace() error {
	if d.DiskLow() {
		return ErrDiskLow
	}
	info, err := os.Stat(d.path)
	if err != nil {
		return err
	}
	free, err := d.statfs(filepath.Dir(d.path))
	if err != nil {
		return err
	}
	size := uint64(max(0, info.Size()))
	if free < d.minFreeBytes || (free-d.minFreeBytes)/2 < size {
		return ErrDiskLow
	}
	return nil
}

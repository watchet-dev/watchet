package api

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/version"
)

// Options specifies the runtime values and callbacks used by operations routes.
type Options struct {
	Started                     time.Time
	DataDir                     string
	Config                      func() []ConfigEntry
	PublicLocked, MachineLocked bool
	Normalize                   func(string) (string, error)
	SetOrigins                  func(string, string)
	EffectiveOrigins            func(settings.Settings) (string, string)
	JobError                    func(context.Context, error)
	Rejected                    func() map[string]uint64
	Logins                      func() [3]uint64
}

// ConfigEntry reports a redacted effective startup setting.
type ConfigEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

type (
	usageCache struct {
		until time.Time
		size  int64
	}
	writerStats struct {
		QueueNormal int    `json:"queue_normal"`
		QueueLow    int    `json:"queue_low"`
		Commits     uint64 `json:"commits"`
		Rollbacks   uint64 `json:"rollbacks"`
		Busy        uint64 `json:"busy"`
		Slow        uint64 `json:"slow"`
	}
)

type systemView struct {
	Version       string        `json:"version"`
	Commit        string        `json:"commit"`
	BuildDate     string        `json:"build_date"`
	GoVersion     string        `json:"go_version"`
	SQLiteVersion string        `json:"sqlite_version"`
	StartedMS     int64         `json:"started_ms"`
	UptimeS       int64         `json:"uptime_s"`
	RSSBytes      uint64        `json:"rss_bytes"`
	Goroutines    int           `json:"goroutines"`
	DataDir       string        `json:"data_dir"`
	DataDirBytes  int64         `json:"data_dir_bytes"`
	DBBytes       int64         `json:"db_bytes"`
	WALBytes      int64         `json:"wal_bytes"`
	DiskFreeBytes uint64        `json:"disk_free_bytes"`
	DiskLow       bool          `json:"disk_low"`
	Config        []ConfigEntry `json:"config"`
	URLLocks      urlLocks      `json:"url_locks"`
	Keyring       keyringInfo   `json:"keyring"`
	Jobs          []jobs.Status `json:"jobs"`
	Writer        writerStats   `json:"writer"`
}

type urlLocks struct {
	Public  bool `json:"public_url"`
	Machine bool `json:"machine_url"`
}

type keyringInfo struct {
	Active string   `json:"active_kid"`
	Kids   []string `json:"kids"`
}

func (a *Routes) system(w http.ResponseWriter, r *http.Request) error {
	now := a.Clock.Now()
	bytes, err := a.usageBytes(r.Context(), now)
	if err != nil {
		return err
	}
	dbPath := filepath.Join(a.Options.DataDir, "watchet.db")
	sqliteVersion, err := db.SQLiteVersion(r.Context(), a.DB.Reader())
	if err != nil {
		return err
	}
	stats := a.DB.Stats()
	return httpx.JSON(w, 200, systemView{
		Version: version.Version, Commit: version.Commit, BuildDate: version.Date, GoVersion: runtime.Version(), SQLiteVersion: sqliteVersion,
		StartedMS: a.Options.Started.UnixMilli(), UptimeS: int64(now.Sub(a.Options.Started) / time.Second), RSSBytes: residentBytes(), Goroutines: runtime.NumGoroutine(),
		DataDir: a.Options.DataDir, DataDirBytes: bytes, DBBytes: fileBytes(dbPath), WALBytes: fileBytes(dbPath + "-wal"),
		DiskFreeBytes: stats.DiskFreeBytes, DiskLow: stats.DiskLow, Config: a.Options.Config(),
		URLLocks: urlLocks{a.Options.PublicLocked, a.Options.MachineLocked},
		Keyring:  keyringInfo{a.Keys.ActiveID(), a.Keys.KIDs()}, Jobs: a.Jobs.Status(),
		Writer: writerStats{stats.QueueNormal, stats.QueueLow, stats.Commits, stats.Rollbacks, stats.Busy, stats.Slow},
	})
}

func (a *Routes) usageBytes(ctx context.Context, now time.Time) (int64, error) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	if now.Before(a.usage.until) {
		return a.usage.size, nil
	}
	var size int64
	err := filepath.WalkDir(a.Options.DataDir, func(path string, d fs.DirEntry, err error) error {
		// Entries that vanish mid-walk (backup temp dirs) or cannot be read (lost+found) are left out.
		if err != nil && path != a.Options.DataDir && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission)) {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	if err != nil {
		return 0, err
	}
	a.usage = usageCache{now.Add(time.Minute), size}
	return size, nil
}

func fileBytes(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func residentBytes() uint64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	file, err := os.Open("/proc/self/status")
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		value, ok := strings.CutPrefix(lines.Text(), "VmRSS:")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) != 2 || fields[1] != "kB" {
			return 0
		}
		kib, _ := strconv.ParseUint(fields[0], 10, 64)
		return kib * 1024
	}
	return 0
}

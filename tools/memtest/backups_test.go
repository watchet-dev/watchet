//go:build memtest

package memtest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/test/backup/backupstest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

type profileBackupJob struct {
	hub    *hubtest.Hub
	admin  *http.Client
	path   string
	source string
}

func (job profileBackupJob) start(t *testing.T) string {
	t.Helper()
	var accepted struct {
		ID string `json:"run_id"`
	}
	job.hub.Do(job.admin, "POST", job.path+"/run", map[string]string{}).Want(t, 202, "").Decode(t, &accepted)
	return accepted.ID
}

func (job profileBackupJob) completed(t *testing.T, id string) bool {
	t.Helper()
	var page struct{ Items []backups.Run }
	job.hub.Do(job.admin, "GET", job.path+"/runs", nil).Want(t, 200, "").Decode(t, &page)
	for _, run := range page.Items {
		if run.ID != id || run.Status == "queued" || run.Status == "running" {
			continue
		}
		if run.Status != "success" {
			t.Fatalf("profile backup %s: %s (%s)", id, run.Status, run.Error)
		}
		return true
	}
	return false
}

func (job profileBackupJob) await(t *testing.T, id string) {
	t.Helper()
	backupstest.Poll(t, 5*time.Minute, "profile backup did not complete", func() bool { return job.completed(t, id) })
}

func profileDirectory(t *testing.T) string {
	t.Helper()
	ssd := os.Getenv("WATCHET_PROFILE_SSD_DIR")
	if ssd == "" {
		t.Fatal("set WATCHET_PROFILE_SSD_DIR to a writable directory on the SSD")
	}
	dir, err := os.MkdirTemp(ssd, "watchet-stage5-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func prepareBackupProfile(t *testing.T, h *hubtest.Hub, admin *http.Client, base string, count, size int) ([]profileBackupJob, int) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Fatal("the backup memory profiles require sqlite3")
	}
	enrolled := backupstest.Enroll(t, h, admin, base, "Backup profile")
	a := backupstest.NewAgentAt(t, profileDirectory(t), h.Origin, enrolled)
	config := new(strings.Builder)
	paths := make(map[string]string, count)
	fmt.Fprintln(config, "sources:")
	for i := range count {
		name := fmt.Sprintf("source-%d", i)
		path := filepath.Join(a.Dir, name+".sqlite")
		paths[name] = path
		fmt.Fprintf(config, "  - name: %s\n    type: sqlite\n    path: %q\n", name, path)
		if i == 0 {
			backupstest.FillSQLite(t, path, size)
		} else {
			backupstest.FillSQLite(t, path, 1)
		}
	}
	backupstest.Write(t, filepath.Join(a.Etc, "databases.yaml"), config.String(), 0o640)
	backupstest.Write(t, filepath.Join(a.Etc, "secrets", "restic.pw"), "fixture-profile-repository-password\n", 0o640)
	backupstest.Restic(t, a, "rest:"+h.Origin+hubtest.API+"/restic/"+enrolled.ServerID+"/", enrolled.ServerID, enrolled.Token, "init")
	pid, _ := a.StartProcess(t)
	var result []profileBackupJob
	backupstest.Poll(t, 15*time.Second, "profile agent did not report ready sources", func() bool {
		var page struct{ Items []backups.JobView }
		h.Do(admin, "GET", base+"/backups/jobs", nil).Want(t, 200, "").Decode(t, &page)
		result = result[:0]
		for _, job := range page.Items {
			if path, ok := paths[job.Source.Name]; ok && job.Source.Present && job.Source.Error == "" {
				result = append(result, profileBackupJob{h, admin, base + "/backups/jobs/" + job.ID, path})
			}
		}
		return len(result) == count
	})
	return result, pid
}

func TestS5_1_S5_9_BackupsProfile(t *testing.T) {
	if *metricsProfile != "backups" && os.Getenv("WATCHET_MEMTEST_PROFILE") != "backups" {
		t.Skip("owner Pi profile, use make memtest-backups")
	}
	h := hubtest.New(t, "watchet")
	h.Dir = profileDirectory(t)
	h.Env = append(h.Env, "WATCHET_BACKUP_MIN_FREE_GB=1")
	h.StartReady(15 * time.Second)
	t.Cleanup(h.Stop)
	admin := h.Client()
	h.CreateAdmin(admin)
	var w struct{ ID string }
	h.Do(admin, "POST", hubtest.API+"/workspaces", map[string]string{"name": "Backup profile", "slug": "backup-profile"}).Want(t, 201, "").Decode(t, &w)
	agentWorkspace(t, h, admin, "backup-profile", w.ID)
	base := hubtest.API + "/w/backup-profile"
	jobs, pid := prepareBackupProfile(t, h, admin, base, 4, 1024)
	idleDeadline := time.Now().Add(10 * time.Minute)
	var idlePeak int64
	for time.Now().Before(idleDeadline) {
		idlePeak = max(idlePeak, readRSS(t, pid))
		if err := clock.Real().Sleep(t.Context(), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	var job profileBackupJob
	for _, candidate := range jobs {
		if filepath.Base(candidate.source) == "source-0.sqlite" {
			job = candidate
		}
	}
	if job.source == "" {
		t.Fatal("1 GiB job was missing")
	}
	id := job.start(t)
	var peak, restic, sqlite int64
	backupstest.Poll(t, 10*time.Minute, "1 GiB backup did not complete", func() bool {
		peak = max(peak, readRSS(t, pid))
		for name, rss := range childRSS(pid) {
			switch name {
			case "restic":
				restic = max(restic, rss)
			case "sqlite3":
				sqlite = max(sqlite, rss)
			}
		}
		return job.completed(t, id)
	})
	uploadGrowth := profileBackupUploads(t, h, admin, base)
	t.Logf("idle agent %d bytes, active agent %d, restic %d, sqlite3 %d, concurrent hub upload growth %d", idlePeak, peak, restic, sqlite, uploadGrowth)
	if idlePeak > 20*mb || peak > 25*mb || uploadGrowth > 10*mb {
		t.Error("Stage 5 backup profile exceeded an RSS limit")
	}
	if restic == 0 || sqlite == 0 {
		t.Error("a child process was missed by RSS sampling")
	}
	if restic > 512<<20 {
		t.Log("owner review: restic backup exceeded 512 MiB")
	}
	profileMaintenanceRSS(t)
}

func childRSS(pid int) map[string]int64 {
	paths, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
	result := make(map[string]int64)
	for _, path := range paths {
		children, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, child := range strings.Fields(string(children)) {
			id, err := strconv.Atoi(child)
			if err != nil {
				continue
			}
			name, err := os.ReadFile("/proc/" + child + "/comm")
			if err != nil {
				continue
			}
			rss, err := residentBytes(id)
			if err == nil {
				key := strings.TrimSpace(string(name))
				result[key] = max(result[key], rss)
			}
		}
	}
	return result
}

func profileBackupUploads(t *testing.T, h *hubtest.Hub, admin *http.Client, base string) int64 {
	t.Helper()
	dir := profileDirectory(t)
	pack := filepath.Join(dir, "pack")
	f, err := os.Create(pack)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	_, err = io.CopyN(io.MultiWriter(f, hash), rand.Reader, 128<<20)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("generate upload fixture: %v, %v", err, closeErr)
	}
	path := fmt.Sprintf("data/%x", hash.Sum(nil))
	clients := make([]backupstest.Client, 4)
	for i := range clients {
		enrolled := backupstest.Enroll(t, h, admin, base, fmt.Sprintf("Upload fixture %d", i))
		clients[i] = backupstest.Client{
			HTTP: h.Client(), URL: h.Origin + hubtest.API + "/restic/" + enrolled.ServerID + "/",
			Username: enrolled.ServerID, Password: enrolled.Token,
		}
		clients[i].Want(t, 200, "POST", "?create=true", nil)
	}
	baseline := readRSS(t, h.PID())
	peak := baseline
	results := make(chan error, len(clients))
	for _, client := range clients {
		go func() {
			file, err := os.Open(pack)
			if err != nil {
				results <- err
				return
			}
			defer file.Close()
			response, err := client.Request(t.Context(), "POST", path, file)
			if err == nil && response.Status != 200 {
				err = fmt.Errorf("pack upload returned %d", response.Status)
			}
			results <- err
		}()
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for remaining := len(clients); remaining > 0; {
		select {
		case err := <-results:
			if err != nil {
				t.Error(err)
			}
			remaining--
		case <-ticker.C:
			peak = max(peak, readRSS(t, h.PID()))
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
	}
	return max(peak, readRSS(t, h.PID())) - baseline
}

func profileMaintenanceRSS(t *testing.T) {
	t.Helper()
	dir := profileDirectory(t)
	bin := backupstest.ResticBinary(t)
	file := filepath.Join(dir, "fixture.sqlite")
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), bin, args...)
		cmd.Env = []string{
			"HOME=" + dir, "GOGC=50", "RESTIC_REPOSITORY=" + filepath.Join(dir, "repo"),
			"RESTIC_PASSWORD=fixture-maintenance-profile-password",
		}
		return cmd
	}
	run := func(args ...string) {
		if err := command(args...).Run(); err != nil {
			t.Fatalf("restic %s: %v", args[0], err)
		}
	}
	run("init")
	for i := range 5 {
		backupstest.FillSQLite(t, file, 1024)
		run("backup", "--tag", fmt.Sprintf("sample-%d", i), file)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	list, err := command("snapshots", "--tag", "sample-0", "--json").Output()
	if err != nil {
		t.Fatalf("list the snapshot to prune: %v", err)
	}
	var expired []struct{ ID string }
	if err := json.Unmarshal(list, &expired); err != nil || len(expired) != 1 || expired[0].ID == "" {
		t.Fatalf("expected one snapshot to prune: %v", err)
	}
	run("forget", expired[0].ID)
	for _, args := range [][]string{{"prune"}, {"check", "--read-data-subset", "5%"}} {
		cmd := command(args...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		peak := sampleRestic(t, cmd.Process.Pid, done)
		t.Logf("restic %s peak RSS %d bytes", args[0], peak)
		if peak > 512<<20 {
			t.Logf("owner review: restic %s exceeded 512 MiB", args[0])
		}
	}
}

func sampleRestic(t *testing.T, pid int, done <-chan error) int64 {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var peak int64
	for {
		select {
		case err := <-done:
			if err != nil || peak == 0 {
				t.Fatalf("restic memory sample incomplete: %v", err)
			}
			return peak
		case <-tick.C:
			if rss, err := residentBytes(pid); err == nil {
				peak = max(peak, rss)
			}
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
	}
}

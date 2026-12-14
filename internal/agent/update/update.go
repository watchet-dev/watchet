// Package update stages GitHub releases for the systemd start hooks.
package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	Binary = "/usr/local/bin/watchet-agent"
	limit  = 64 << 20
)

type Updater struct {
	Dir, Bin, Current, Origin string
	Client                    *http.Client
}

// releaseBase is compiled in so that a hub cannot redirect agent downloads.
const releaseBase = "https://github.com/watchet-dev/watchet"

func New(dir, current string) Updater {
	return Updater{Dir: dir, Bin: Binary, Current: current, Origin: releaseBase, Client: &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) >= 10 {
				return errors.New("invalid release redirect")
			}
			return nil
		},
	}}
}

func arch() string {
	if runtime.GOARCH == "arm" {
		return "armv7"
	}
	return runtime.GOARCH
}

func (u Updater) fetch(ctx context.Context, target, file string, maxBytes int64) ([]byte, error) {
	if !strings.HasPrefix(u.Origin, "https://") {
		return nil, errors.New("agent release repository is not configured")
	}
	url := u.Origin + "/releases/download/v" + strings.TrimPrefix(target, "v") + "/" + file
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("download returned %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, errors.New("invalid release download")
	}
	return data, nil
}

func Target(args []byte) string {
	var a struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	canonical, _ := json.Marshal(a)
	// The hub sends the bare version; the "v" belongs only to the release tag in the download path.
	if !bytes.Equal(canonical, args) || strings.HasPrefix(a.Version, "v") {
		return ""
	}
	return a.Version
}

func (u Updater) Stage(ctx context.Context, args []byte, progress func(any)) error {
	target := Target(args)
	if !release.Newer(target, u.Current) {
		return errors.New("expected a newer agent version only")
	}
	progress(map[string]string{"phase": "downloading"})
	data, err := u.fetch(ctx, target, "watchet-agent-"+arch(), limit)
	if err != nil {
		return err
	}
	progress(map[string]string{"phase": "verifying"})
	if err = u.verify(ctx, target, data); err != nil {
		return err
	}
	return atomicWrite(u.Dir+"/candidate", []byte(target+"\n"), data)
}

func (u Updater) verify(ctx context.Context, target string, data []byte) error {
	sums, err := u.fetch(ctx, target, "SHA256SUMS", 64<<10)
	if err != nil {
		return fmt.Errorf("release checksums: %w", err)
	}
	want := fmt.Sprintf("%x  watchet-agent-%s", sha256.Sum256(data), arch())
	for line := range strings.Lines(string(sums)) {
		if strings.TrimSuffix(line, "\n") == want {
			return nil
		}
	}
	return errors.New("missing or mismatched SHA-256 checksum")
}

func atomicWrite(path string, parts ...[]byte) error {
	// Named after the target so the start hook, installer and uninstall can find an interrupted write.
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	for _, part := range parts {
		if _, err = f.Write(part); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Apply runs before service startup. Only verified bytes cross the privilege boundary.
func (u Updater) Apply(ctx context.Context) error {
	old := u.Bin + ".previous"
	root, err := os.OpenRoot(u.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile("candidate", os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if err = root.Remove("candidate"); err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+128))
	if err != nil {
		return err
	}
	v, body, ok := bytes.Cut(raw, []byte("\n"))
	if !ok || len(body) == 0 || len(body) > limit || !release.Newer(string(v), u.Current) {
		return errors.New("invalid update candidate")
	}
	// The staging directory is writable by the service account. Fetch the trusted digest again.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err = u.verify(ctx, string(v), body); err != nil {
		return err
	}
	next := u.Bin + ".next"
	if err = atomicWrite(next, body); err != nil {
		return err
	}
	defer os.Remove(next)
	installed, err := os.Stat(u.Bin)
	if err != nil {
		return err
	}
	if err = os.Chmod(next, installed.Mode().Perm()&0o755); err != nil {
		return err
	}
	if err = os.Link(u.Bin, old); err != nil {
		return err
	}
	if err = os.Rename(next, u.Bin); err != nil {
		_ = os.Remove(old)
		return err
	}
	// Make the backup link and the swap durable before the new binary starts and reports success.
	return syncDir(filepath.Dir(u.Bin))
}

func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Confirm waits for a successful hub handshake before allowing systemd to commit.
func (u Updater) Confirm(ctx context.Context, target string, online func(context.Context) (uint64, error)) error {
	if target == "" || target != u.Current {
		return errors.New("agent update failed or rolled back before reconnect")
	}
	if _, err := online(ctx); err != nil {
		return err
	}
	if err := atomicWrite(u.Dir+"/update-ready", []byte(target)); err != nil {
		return err
	}
	for {
		if _, err := os.Stat(u.Bin + ".previous"); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err := clock.Real().Sleep(ctx, 100*time.Millisecond); err != nil {
			return err
		}
	}
}

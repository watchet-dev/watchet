//go:build itest

package acceptance

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func watchSockets(t *testing.T, pid int) func() {
	t.Helper()
	root := fmt.Sprintf("/proc/%d", pid)
	if err := checkSockets(root); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				done <- nil
				return
			case <-ticker.C:
				if err := checkSockets(root); err != nil {
					done <- err
					return
				}
			}
		}
	}()
	var once sync.Once
	finish := func() {
		once.Do(func() {
			close(stop)
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(finish)
	return finish
}

func checkSockets(root string) error {
	fds, err := os.ReadDir(filepath.Join(root, "fd"))
	if errors.Is(err, os.ErrNotExist) {
		return nil // The monitored child has exited.
	}
	if err != nil {
		return err
	}
	inodes := make(map[string]bool)
	for _, fd := range fds {
		dest, err := os.Readlink(filepath.Join(root, "fd", fd.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue // Descriptor closed between enumeration and readlink.
		}
		if err != nil {
			return err
		}
		if inode, ok := strings.CutPrefix(dest, "socket:["); ok {
			inodes[strings.TrimSuffix(inode, "]")] = true
		}
	}
	for _, family := range []string{"tcp", "tcp6"} {
		table, err := os.ReadFile(filepath.Join(root, "net", family))
		if errors.Is(err, os.ErrNotExist) {
			continue // The monitored child has exited.
		}
		if err != nil {
			return err
		}
		for line := range strings.SplitSeq(string(table), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 10 || !inodes[fields[9]] {
				continue
			}
			address, _, _ := strings.Cut(fields[2], ":")
			ip, err := hex.DecodeString(address)
			if err != nil || len(ip) != 4 && len(ip) != 16 {
				return errors.New("invalid kernel socket address")
			}
			for index := 0; index < len(ip); index += 4 {
				ip[index], ip[index+1], ip[index+2], ip[index+3] = ip[index+3], ip[index+2], ip[index+1], ip[index]
			}
			if addr := net.IP(ip); !addr.IsLoopback() && !addr.IsUnspecified() {
				return fmt.Errorf("non-loopback TCP socket owned by hub: %s", addr)
			}
		}
	}
	return nil
}

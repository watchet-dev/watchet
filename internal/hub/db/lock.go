package db

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// LockDataDir ensures there is only one server or stopped-hub operation.
func LockDataDir(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("data dir may not be writable by group or others")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "watchet.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another watchet process uses this data dir")
		}
		return nil, err
	}
	return lock, nil
}

// LockMaintenance keeps stopped-hub operations exclusive of online CLI commands.
func LockMaintenance(dir string, exclusive bool) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(dir, ".maintenance.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(lock.Fd()), mode|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another watchet maintenance operation uses this data dir")
		}
		return nil, err
	}
	return lock, nil
}

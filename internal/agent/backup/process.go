package backup

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// toolPath resolves programs only through absolute PATH entries. An explicit
// path supplied to the local CLI can be relative to the caller's directory.
func toolPath(name, search string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		return name, nil
	}
	if !fs.ValidPath(name) || name == "." {
		return "", os.ErrNotExist
	}
	for _, dir := range filepath.SplitList(search) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if info, err := fs.Stat(os.DirFS(dir), name); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return filepath.Join(dir, name), nil
		}
	}
	return "", os.ErrNotExist
}

type childProcess struct {
	process *os.Process
	output  <-chan error
	stderr  <-chan error
	group   bool
}

func startProcess(argv []string, search string, env []string, out, stderr io.Writer, group bool) (childProcess, error) {
	path, err := toolPath(argv[0], search)
	if err != nil {
		return childProcess{}, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return childProcess{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return childProcess{}, err
	}
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		return childProcess{}, err
	}
	defer outWrite.Close()
	errRead, errWrite, err := os.Pipe()
	if err != nil {
		_ = outRead.Close()
		return childProcess{}, err
	}
	defer errWrite.Close()
	p, err := os.StartProcess(path, argv, &os.ProcAttr{
		Env: env, Files: []*os.File{nil, outWrite, errWrite}, Sys: &syscall.SysProcAttr{Setpgid: group},
	})
	if err != nil {
		_ = outRead.Close()
		_ = errRead.Close()
		return childProcess{}, err
	}
	child := childProcess{process: p, group: group}
	child.output = child.drain(outRead, out)
	child.stderr = child.drain(errRead, stderr)
	return child, nil
}

func (p childProcess) drain(src *os.File, dst io.Writer) <-chan error {
	done := make(chan error, 1)
	go func() {
		defer src.Close()
		_, err := io.CopyBuffer(dst, struct{ io.Reader }{src}, make([]byte, 256<<10))
		if err != nil {
			_ = p.signal(syscall.SIGKILL)
		}
		done <- err
	}()
	return done
}

func (p childProcess) signal(sig syscall.Signal) error {
	if p.group {
		return syscall.Kill(-p.process.Pid, sig)
	}
	return p.process.Signal(sig)
}

func (p childProcess) wait() (int, error) {
	state, err := p.process.Wait()
	err = errors.Join(err, <-p.output, <-p.stderr)
	if state == nil {
		return -1, err
	}
	return state.ExitCode(), err
}

func runProcess(ctx context.Context, argv []string, search string, env []string, stdout, stderr io.Writer, group bool) (int, error) {
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	child, err := startProcess(argv, search, env, stdout, stderr, group)
	if err != nil {
		return -1, err
	}
	stop := context.AfterFunc(ctx, func() { _ = child.signal(syscall.SIGKILL) })
	defer stop()
	code, err := child.wait()
	return code, errors.Join(err, ctx.Err())
}

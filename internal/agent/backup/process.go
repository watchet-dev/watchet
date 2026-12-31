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
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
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

// LocalCommand invokes a database tool without a shell. Setup can drop to the
// database owner or the agent user and deliver SQL on stdin.
type LocalCommand struct {
	Argv, Env      []string
	Search         string
	User           *syscall.Credential
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// Grace is the time between SIGTERM and SIGKILL when the context ends; 0 kills at once.
	Grace time.Duration
}

func (command LocalCommand) Run(ctx context.Context) (int, error) {
	return command.run(ctx, true)
}

func startProcess(command LocalCommand, group bool) (childProcess, error) {
	path, err := toolPath(command.Argv[0], command.Search)
	if err != nil {
		return childProcess{}, err
	}
	// Keep the symlink: Debian's pg_wrapper picks the client by its invoked name.
	path, err = filepath.Abs(path)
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
	var input, writeInput *os.File
	if command.Stdin != nil {
		input, writeInput, err = os.Pipe()
		if err != nil {
			_ = outRead.Close()
			_ = errRead.Close()
			return childProcess{}, err
		}
		defer input.Close()
	}
	p, err := os.StartProcess(path, command.Argv, &os.ProcAttr{
		Env: command.Env, Files: []*os.File{input, outWrite, errWrite},
		Sys: &syscall.SysProcAttr{Setpgid: group, Credential: command.User},
	})
	if err != nil {
		_ = outRead.Close()
		_ = errRead.Close()
		if writeInput != nil {
			_ = writeInput.Close()
		}
		return childProcess{}, err
	}
	child := childProcess{process: p, group: group}
	child.output = child.drain(outRead, command.Stdout)
	child.stderr = child.drain(errRead, command.Stderr)
	if writeInput != nil {
		go func() {
			defer writeInput.Close()
			_, _ = io.Copy(writeInput, command.Stdin)
		}()
	}
	return child, nil
}

func (p childProcess) drain(src *os.File, dst io.Writer) <-chan error {
	if dst == nil {
		dst = io.Discard
	}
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
	return LocalCommand{Argv: argv, Search: search, Env: env, Stdout: stdout, Stderr: stderr}.run(ctx, group)
}

func (command LocalCommand) run(ctx context.Context, group bool) (int, error) {
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	child, err := startProcess(command, group)
	if err != nil {
		return -1, err
	}
	ended := make(chan struct{})
	defer close(ended)
	stop := context.AfterFunc(ctx, func() {
		if command.Grace > 0 {
			_ = child.signal(syscall.SIGTERM)
			timer := clock.Real().NewTimer(command.Grace)
			defer timer.Stop()
			select {
			case <-ended:
				return
			case <-timer.C():
			}
		}
		_ = child.signal(syscall.SIGKILL)
	})
	defer stop()
	code, err := child.wait()
	return code, errors.Join(err, ctx.Err())
}

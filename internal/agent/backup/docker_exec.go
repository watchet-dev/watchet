package backup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/redact"
)

var envName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func DockerExec(ctx context.Context, args []string, docker Execer, getenv func(string) string, out, errOut io.Writer) int {
	var env []string
	for len(args) >= 2 && args[0] == "--env" && envName.MatchString(args[1]) {
		env = append(env, args[1]+"="+getenv(args[1]))
		args = args[2:]
	}
	if len(args) < 3 || !containerName.MatchString(args[0]) || args[1] != "--" {
		fmt.Fprintln(errOut, "usage: watchet-agent docker-exec [--env NAME] CONTAINER -- COMMAND")
		return 125
	}
	// A broken output pipe would end this process before it can stop the tool in the container.
	signal.Ignore(syscall.SIGPIPE)
	container, tool := args[0], args[2:]
	pid := &pidLine{out: errOut}
	// Docker reports a missing shell on standard output, which would end up in the dump: ask before the dump starts.
	code, err := docker.Exec(ctx, container, []string{"sh", "-c", ":"}, nil, nil, io.Discard, io.Discard)
	switch {
	case err != nil:
	case code == 0:
		code, err = docker.Exec(ctx, container, append([]string{"sh", "-c", reportPID, "sh"}, tool...), env, nil, out, pid)
	default:
		// Without a shell the tool runs all the same, only nothing can stop it early.
		code, err = docker.Exec(ctx, container, tool, env, nil, out, errOut)
	}
	pid.flush()
	if err != nil {
		stopInContainer(ctx, docker, container, pid.value)
		fmt.Fprintln(errOut, redact.String(err.Error()))
		return 125
	}
	return code
}

// reportPID names the process on the first line of standard error, then becomes the tool under the same number.
const reportPID = `echo "watchet-pid:$$" >&2; exec "$@"`

// toolGrace is what a dump tool gets to end by itself. It covers stopInContainer, which docker-exec runs meanwhile.
const toolGrace = 8 * time.Second

// stopInContainer ends a tool whose run is over: Docker lets it go on after its client left, and until then a dump
// keeps its snapshot and its table locks (S5-DCK-1). The caller's context has usually ended already.
func stopInContainer(ctx context.Context, docker Execer, container string, pid int) {
	if pid <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = docker.Exec(ctx, container, []string{"sh", "-c", `kill "$1"`, "sh", strconv.Itoa(pid)}, nil, nil, io.Discard, io.Discard)
}

// pidLine takes the line of reportPID out of standard error and passes the rest on.
type pidLine struct {
	out   io.Writer
	held  bytes.Buffer
	done  bool
	value int
}

func (p *pidLine) Write(data []byte) (int, error) {
	if p.done {
		return p.out.Write(data)
	}
	p.held.Write(data)
	line, rest, found := bytes.Cut(p.held.Bytes(), []byte("\n"))
	if !found && p.held.Len() < 64 {
		return len(data), nil
	}
	if number, ok := bytes.CutPrefix(line, []byte("watchet-pid:")); found && ok {
		p.value, _ = strconv.Atoi(string(number))
		p.held.Next(p.held.Len() - len(rest))
	}
	p.flush()
	return len(data), nil
}

func (p *pidLine) flush() {
	p.done = true
	_, _ = p.held.WriteTo(p.out)
}

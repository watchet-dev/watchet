package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type execFunc func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error)

func (f execFunc) Exec(ctx context.Context, container string, argv, env []string, in io.Reader, out, stderr io.Writer) (int, error) {
	return f(ctx, container, argv, env, in, out, stderr)
}

func TestS5_DMP_3_DockerExecCommand(t *testing.T) {
	t.Setenv("TOOL_OPTION", "sample")
	var stderr bytes.Buffer
	client := execFunc(func(_ context.Context, container string, argv, env []string, in io.Reader, _, _ io.Writer) (int, error) {
		if strings.Join(argv, " ") == "sh -c :" {
			return 0, nil
		}
		if container != "db" || strings.Join(argv, " ") != "sh -c "+reportPID+" sh tool arg" || strings.Join(env, " ") != "TOOL_OPTION=sample" || in != nil {
			t.Error("incorrect exec input")
		}
		return 23, nil
	})
	args := []string{"--env", "TOOL_OPTION", "db", "--", "tool", "arg"}
	if code := DockerExec(t.Context(), args, client, os.Getenv, io.Discard, &stderr); code != 23 {
		t.Fatalf("exec code %d: %s", code, stderr.String())
	}
	client = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		return -1, errors.New(`container "db" is unavailable`)
	}
	if code := DockerExec(t.Context(), args, client, os.Getenv, io.Discard, &stderr); code != 125 || !strings.Contains(stderr.String(), `"db"`) {
		t.Fatalf("unavailable code %d: %s", code, stderr.String())
	}
}

// Docker does not end a process whose client is gone: the agent has to.
func TestS5_DCK_1_EndedRunStopsTheToolInTheContainer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var calls []string
	client := execFunc(func(ctx context.Context, container string, argv, _ []string, _ io.Reader, _, stderr io.Writer) (int, error) {
		calls = append(calls, container+" "+strings.Join(argv[2:], " "))
		if len(calls) == 2 {
			_, _ = io.WriteString(stderr, "watchet-")
			_, _ = io.WriteString(stderr, "pid:42\nnotice")
			cancel() // the run times out
		}
		return 0, ctx.Err()
	})
	var stderr bytes.Buffer
	if code := DockerExec(ctx, []string{"db", "--", "pg_dump"}, client, os.Getenv, io.Discard, &stderr); code != 125 {
		t.Fatalf("exit code %d", code)
	}
	if len(calls) != 3 || calls[2] != `db kill "$1" sh 42` {
		t.Fatalf("calls %q", calls)
	}
	if strings.Contains(stderr.String(), "watchet-pid") || !strings.HasPrefix(stderr.String(), "notice") {
		t.Fatalf("standard error %q", stderr.String())
	}
}

func TestS5_DCK_1_ContainerWithoutAShell(t *testing.T) {
	var calls [][]string
	client := execFunc(func(_ context.Context, _ string, argv, _ []string, _ io.Reader, out, _ io.Writer) (int, error) {
		calls = append(calls, argv)
		if argv[0] == "sh" {
			_, _ = io.WriteString(out, "OCI runtime exec failed: exec: \"sh\": executable file not found in $PATH\r\n")
			return 127, nil
		}
		_, _ = io.WriteString(out, "PGDMP")
		return 0, nil
	})
	var out bytes.Buffer
	if code := DockerExec(t.Context(), []string{"db", "--", "pg_dump", "-Fc"}, client, os.Getenv, &out, io.Discard); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if len(calls) != 2 || strings.Join(calls[1], " ") != "pg_dump -Fc" || out.String() != "PGDMP" {
		t.Fatalf("calls %q, output %q", calls, out.String())
	}
}

// docker-exec needs a moment after the end of a run to stop its tool in the container.
func TestS5_DCK_1_DumpCheckLetsTheToolEndItself(t *testing.T) {
	stopped := filepath.Join(t.TempDir(), "stopped")
	started := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	script := `trap 'sleep 0.3; echo done >"` + stopped + `"; exit 1' TERM; echo started; while :; do sleep 0.05; done`
	code := DumpCheck(ctx, []string{"--type", "postgres", "--", "sh", "-c", script}, "/usr/bin:/bin", &firstWrite{started: started}, io.Discard)
	if _, err := os.Stat(stopped); err != nil || code != 2 {
		t.Fatalf("exit code %d, the tool was killed: %v", code, err)
	}
}

type firstWrite struct {
	started chan struct{}
	once    sync.Once
}

func (w *firstWrite) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	return len(p), nil
}

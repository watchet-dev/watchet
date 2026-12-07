package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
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
		if container != "db" || strings.Join(argv, " ") != "tool arg" || strings.Join(env, " ") != "TOOL_OPTION=sample" || in != nil {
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

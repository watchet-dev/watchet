package backup

import (
	"context"
	"fmt"
	"io"
	"regexp"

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
	code, err := docker.Exec(ctx, args[0], args[2:], env, nil, out, errOut)
	if err != nil {
		fmt.Fprintln(errOut, redact.String(err.Error()))
		return 125
	}
	return code
}

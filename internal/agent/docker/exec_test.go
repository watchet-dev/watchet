package docker

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
)

func TestS5_DCK_1_ExecSplitsFramesAndClosesStdin(t *testing.T) {
	socket := socketServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /containers/db/exec":
			var create struct {
				Cmd, Env                                []string
				AttachStdin, AttachStdout, AttachStderr bool
				Tty                                     bool
			}
			if err := json.NewDecoder(r.Body).Decode(&create); err != nil || !create.AttachStdin || !create.AttachStdout ||
				!create.AttachStderr || create.Tty || strings.Join(create.Cmd, " ") != "tool arg" || strings.Join(create.Env, " ") != "NAME=value" {
				t.Errorf("create request: %+v %v", create, err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"Id":"run"}`)
		case "POST /exec/run/start":
			var start struct{ Detach, Tty bool }
			if err := json.NewDecoder(r.Body).Decode(&start); err != nil || start.Detach || start.Tty {
				t.Errorf("start request %+v %v", start, err)
			}
			if r.Header.Get("Upgrade") != "tcp" || !strings.EqualFold(r.Header.Get("Connection"), "Upgrade") {
				t.Error("missing Docker upgrade headers")
			}
			connection, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer connection.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = rw.Flush()
			stdin, err := io.ReadAll(rw)
			if err != nil || string(stdin) != "sql input" {
				t.Errorf("stdin %q %v", stdin, err)
			}
			for _, frame := range []struct {
				stream byte
				data   string
			}{{1, string(stdin)}, {2, "diagnostic"}, {1, "!"}} {
				header := [8]byte{frame.stream}
				binary.BigEndian.PutUint32(header[4:], uint32(len(frame.data)))
				for _, part := range [][]byte{header[:3], header[3:], []byte(frame.data[:1]), []byte(frame.data[1:])} {
					_, _ = rw.Write(part)
					_ = rw.Flush()
				}
			}
		case "GET /exec/run/json":
			_, _ = fmt.Fprint(w, `{"ExitCode":19}`)
		default:
			http.NotFound(w, r)
		}
	})
	client := New(nil, socket, clock.Real(), nil)
	var out, stderr bytes.Buffer
	code, err := client.Exec(t.Context(), "db", []string{"tool", "arg"}, []string{"NAME=value"}, strings.NewReader("sql input"), &out, &stderr)
	if err != nil || code != 19 || out.String() != "sql input!" || stderr.String() != "diagnostic" {
		t.Fatalf("exec: %d %v %q %q", code, err, out.String(), stderr.String())
	}
	if _, err := client.Exec(t.Context(), "missing", []string{"tool"}, nil, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing container: %v", err)
	}
}

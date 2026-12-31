package backups_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/installer"
	"github.com/watchet-dev/watchet/internal/proto"
)

type backupAgentOutput struct {
	*conn.Client
	results chan proto.Envelope
}

func (*backupAgentOutput) Send(context.Context, proto.Envelope) error { return nil }
func (o *backupAgentOutput) Durable(_ context.Context, frame proto.Envelope) error {
	o.results <- frame
	return nil
}

type backupFixtureSender struct{ module.Sender }

func (backupFixtureSender) Durable(string, any) error { return nil }

func writeExecutable(t *testing.T, path, script string) {
	t.Helper()
	// A process that another test starts now would hold the file open for writing, and running it would fail (ETXTBSY).
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestS5_DMP_4_S5_DMP_6_RealResticBackupThroughHub(t *testing.T) {
	if slices.Contains(os.Args, "--") {
		runDumpCheckFixture()
		return
	}
	t.Parallel()
	fixture := newStorageFixture(t)
	pinned := fixtureRestic(t, fixture)
	pinned(fixture.server, fixture.token, "init")
	tools, etc, cache := t.TempDir(), t.TempDir(), t.TempDir()
	options := backup.Options{
		Etc: etc, Cache: cache, Search: tools, Restic: filepath.Join(tools, "restic"),
		Self: filepath.Join(tools, "watchet-agent"), AgentToken: fixture.token, ServerID: func() string { return fixture.server },
		HubSocket: "wss" + strings.TrimPrefix(fixture.hub.URL(), "https") + "/api/watchet/agent/ws", Clock: clock.Real(),
	}
	secrets := filepath.Join(etc, "secrets")
	if err := os.Mkdir(secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"restic.pw": "fixture-repository-password", "database.pw": "database-fixture-value"} {
		if err := os.WriteFile(filepath.Join(secrets, name), []byte(value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	request, err := fixture.request(t.Context(), "GET", "keys/", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := fixture.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	cert := filepath.Join(options.Etc, "fixture.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: response.TLS.PeerCertificates[0].Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := os.Getenv("WATCHET_TEST_RESTIC")
	if binary == "" {
		binary = filepath.Join("..", "..", "..", ".cache", "restic", installer.ResticVersion, "restic")
	}
	binary, err = filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(binary); err != nil {
		t.Fatalf("pinned restic missing, run make restic-bin: %v", err)
	}
	writeExecutable(t, options.Restic, `exec `+strconv.Quote(binary)+` --cacert `+strconv.Quote(cert)+` "$@"`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dockerSocket := fixtureDockerSocket(t)
	options.Docker = docker.New(nil, dockerSocket, options.Clock, nil)
	helper := `exec ` + strconv.Quote(self) + ` -test.run '^TestS5_DMP_4_S5_DMP_6_RealResticBackupThroughHub$' -- `
	writeExecutable(t, options.Self, "export BACKUP_FIXTURE_SOCKET="+strconv.Quote(dockerSocket)+"\n"+helper+`"$@"`)
	for _, tool := range []string{"pg_dump", "mariadb-dump", "sqlite3"} {
		writeExecutable(t, filepath.Join(tools, tool), helper+tool+` "$@"`)
	}
	file := filepath.Join(etc, "databases.yaml")
	embedded := filepath.Join(etc, "app.sqlite")
	if err := os.WriteFile(embedded, []byte("SQLite format 3\x00fixture-sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := fmt.Appendf(nil, `sources:
  - name: shop
    type: postgres
    database: shop
    host: localhost
    password_file: %[1]s
  - name: blog
    type: mysql
    database: blog
    host: localhost
    password_file: %[1]s
  - name: embedded
    type: sqlite
    path: %[2]s
  - name: container
    type: postgres
    database: fixture
    docker: fixture-db
    password_file: %[1]s
`, filepath.Join(secrets, "database.pw"), embedded)
	if err := os.WriteFile(file, config, 0o600); err != nil {
		t.Fatal(err)
	}
	engine := backup.New(options)
	modules, commands := &module.Registry{}, &agentcmd.Registry{}
	if err := engine.Register(modules, commands); err != nil {
		t.Fatal(err)
	}
	if err := modules.Start(t.Context(), backupFixtureSender{}); err != nil {
		t.Fatal(err)
	}
	modules.Apply(fmt.Appendf(nil, `{"backup":{"repo_url":%q}}`, fixture.url()))
	output := &backupAgentOutput{Client: &conn.Client{Clock: options.Clock}, results: make(chan proto.Envelope, 2)}
	runner, err := agentcmd.Open(t.Context(), t.TempDir(), options.Clock, commands, output)
	if err != nil {
		t.Fatal(err)
	}
	for i, source := range []string{"shop", "blog", "embedded", "container"} {
		id := fmt.Sprintf("01J%023d", i+1)
		args := fmt.Appendf(nil, `{"run_id":%q,"job_id":"01J00000000000000000000002","source":%q,"slot_ms":0}`, id, source)
		command, err := output.New("command", nil, proto.Command{Name: "backup.run", TimeoutS: 120, Args: args})
		if err != nil {
			t.Fatal(err)
		}
		runner.Handle(command)
		var result proto.CommandResult
		select {
		case frame := <-output.results:
			if err := json.Unmarshal(frame.Data, &result); err != nil || frame.Type != "command_result" || !result.OK {
				t.Fatalf("backup command result: %v (%v)", result.Error, err)
			}
		case <-time.After(60 * time.Second):
			t.Fatal("real backup did not report a result")
		}
		var got backup.RunResult
		if err := json.Unmarshal(result.Result, &got); err != nil {
			t.Fatal(err)
		}
		if !got.OK || got.Snapshot == nil || got.Snapshot.Size == 0 || got.Snapshot.File != []string{"shop.dump", "blog.sql", "embedded.sqlite", "container.dump"}[i] {
			t.Fatalf("real restic %s: %q (%s)", source, got.Error, got.LogTail)
		}
	}
	listing := bytes.TrimSpace(pinned(fixture.server, fixture.token, "snapshots"))
	var listed []json.RawMessage
	if bytes.Contains(listing, []byte{'\n'}) || json.Unmarshal(listing, &listed) != nil || len(listed) != 4 {
		t.Fatal("unexpected snapshot listing format from pinned restic")
	}
}

func runDumpCheckFixture() {
	index := slices.Index(os.Args, "--")
	if index+1 >= len(os.Args) {
		os.Exit(2)
	}
	canaries := []string{os.Getenv("RESTIC_REST_PASSWORD"), "fixture-repository-password", "database-fixture-value"}
	for _, pid := range []int{os.Getpid(), os.Getppid()} {
		argv, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
		if err != nil {
			os.Exit(2)
		}
		for _, secret := range canaries {
			if secret != "" && strings.Contains(string(argv), secret) {
				fmt.Fprintln(os.Stderr, "secret appeared in process arguments")
				os.Exit(2)
			}
		}
	}
	tool, args := os.Args[index+1], os.Args[index+2:]
	if tool == "dump-check" {
		os.Exit(backup.DumpCheck(context.Background(), args, os.Getenv("PATH"), os.Stdout, os.Stderr))
	}
	if tool == "docker-exec" {
		client := docker.New(nil, os.Getenv("BACKUP_FIXTURE_SOCKET"), clock.Real(), nil)
		os.Exit(backup.DockerExec(context.Background(), args, client, os.Getenv, os.Stdout, os.Stderr))
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println(tool, "fixture")
		os.Exit(0)
	}
	switch tool {
	case "pg_dump":
		fmt.Print("PGDMPfixture-postgres")
	case "mariadb-dump":
		fmt.Print("SELECT 1;\n-- Dump completed\n")
	case "sqlite3":
		if command, ok := strings.CutPrefix(args[len(args)-1], ".backup "); ok && args[0] == "-bail" {
			name, err := strconv.Unquote(command)
			if err != nil || os.WriteFile(name, []byte("SQLite format 3\x00fixture-sqlite"), 0o600) != nil {
				os.Exit(2)
			}
		} else {
			fmt.Println("ok")
		}
	default:
		os.Exit(2)
	}
	os.Exit(0)
}

func fixtureDockerSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "watchet-backup-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /containers/fixture-db/exec", func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Cmd, Env []string }
		err := json.NewDecoder(r.Body).Decode(&request)
		if len(request.Cmd) > 2 && request.Cmd[0] == "sh" {
			if request.Cmd[2] == ":" {
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"Id":"shell"}`)
				return
			}
			request.Cmd = request.Cmd[min(4, len(request.Cmd)):]
		}
		if err != nil || len(request.Cmd) < 2 || request.Cmd[0] != "pg_dump" ||
			strings.Contains(strings.Join(request.Cmd, " "), "database-fixture-value") {
			t.Error("invalid Docker exec argv")
			http.Error(w, "invalid exec", http.StatusBadRequest)
			return
		}
		id := "version"
		if request.Cmd[1] != "--version" {
			id = "dump"
			if !slices.Contains(request.Env, "PGPASSWORD=database-fixture-value") {
				t.Error("missing simulated Docker password environment")
			}
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"Id":%q}`, id)
	})
	mux.HandleFunc("POST /exec/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		conn, streams, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = streams.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		value := "pg_dump fixture\n"
		if r.PathValue("id") == "dump" {
			value = "PGDMPfixture-container"
		}
		var frame [8]byte
		frame[0] = 1
		binary.BigEndian.PutUint32(frame[4:], uint32(len(value)))
		_, _ = streams.Write(frame[:])
		_, _ = streams.WriteString(value)
		_ = streams.Flush()
	})
	mux.HandleFunc("GET /exec/{id}/json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"ExitCode":0}`)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return socket
}

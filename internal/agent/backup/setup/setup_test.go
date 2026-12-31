package setup

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/release"
)

func TestS5_SET_2_DiscoveryAndDotenv(t *testing.T) {
	for image, expected := range map[string]string{"postgres:16": "postgres", "registry:5000/team/postgres@sha256:0": "postgres", "mariadb:11.4": "mysql", "library/mysql": "mysql", "registry/other-postgres": "", "registry/postgresql": ""} {
		if kind := imageKind(image); kind != expected {
			t.Errorf("%s resolved as %q", image, kind)
		}
	}
	values := parseEnv(strings.NewReader(`# comment
export DB_CONNECTION=mysql
DB_HOST='project-db'
DB_DATABASE="example # name"
DB_PASSWORD='literal#!'
DB_PORT=3307 # inline comment
DB_USERNAME=${UNRESOLVED}
`))
	if values["DB_CONNECTION"] != "mysql" || values["DB_HOST"] != "project-db" || values["DB_DATABASE"] != "example # name" || values["DB_PORT"] != "3307" || values["DB_USERNAME"] != "" || values["DB_PASSWORD"] != "literal#!" {
		t.Fatal("dotenv quoting or substitution differs from the contract")
	}
	containers := map[string]databaseServer{"project-db": {Kind: "mysql", Container: "container1"}}
	if got, issue := applicationSource(values, "/srv/app", containers); issue != "" || got.Docker != "container1" || got.Database != "example # name" {
		t.Fatalf("service-addressed application: %+v %q", got, issue)
	}
	values["DB_HOST"] = "over.the.network"
	if _, issue := applicationSource(values, "/srv/app", containers); issue != "remote database hosts are not supported" {
		t.Fatalf("unexpected remote host result %q", issue)
	}
	for _, database := range []string{"postgres", "template1", "mysql", "sys", "information_schema", "performance_schema"} {
		if !systemDatabase(database) {
			t.Errorf("system database %q accepted", database)
		}
	}
}

func TestS5_SET_2_NonDefaultMySQLDoesNotUseTheDiscoveredDefaultSocket(t *testing.T) {
	defaultServer := databaseServer{Kind: "mysql", Socket: "/var/run/mysqld/mysqld.sock"}
	aliases := map[string]databaseServer{applicationServerKey(backup.Source{Type: "mysql", Port: 3306}): defaultServer}
	source := backup.Source{Type: "mysql", Host: "127.0.0.1", Port: 3307}
	if _, ok := aliases[applicationServerKey(source)]; ok {
		t.Fatal("the non-default port matched the default socket")
	}
}

func TestS5_SET_3_NamesAndSelection(t *testing.T) {
	names := map[string]bool{"sales-test": true, "sales-test-2": true}
	if got := uniqueName("Sales Test", names); got != "sales-test-3" {
		t.Fatalf("name %q", got)
	}
	for _, selection := range []struct {
		input    string
		count    int
		terminal bool
		yes      bool
	}{{"all", 3, true, false}, {"none", 0, true, false}, {"1, 3", 2, true, false}, {"", 3, false, true}} {
		found, err := choose(strings.NewReader(selection.input+"\n"), 3, selection.terminal, selection.yes)
		if err != nil || len(found) != selection.count {
			t.Errorf("selection %q: %v %v", selection.input, found, err)
		}
	}
	if _, err := choose(strings.NewReader("all\n"), 3, false, false); err == nil || err.Error() != "use --yes" {
		t.Fatalf("missing terminal error %v", err)
	}
}

func TestS5_SET_4_S5_SET_5_S5_SET_7_GrantSQL(t *testing.T) {
	postgres := postgresGrant([]string{`sales"db`}, true, false, false, "fixture-password")
	if !strings.Contains(postgres, `GRANT CONNECT ON DATABASE "sales""db" TO watchet_backup`) || !strings.Contains(postgres, "GRANT pg_read_all_data") || !strings.Contains(postgres, "ALTER ROLE watchet_backup BYPASSRLS") {
		t.Fatal("incomplete PostgreSQL grants")
	}
	if sql := postgresGrant([]string{"app"}, false, false, false, ""); strings.Contains(sql, "PASSWORD") {
		t.Fatal("local trust plan added a password")
	}
	for _, maria := range []bool{false, true} {
		grant := mysqlGrant(maria, true, false, "fixture-password")
		if strings.Contains(grant, "'%'") || !strings.Contains(grant, "'watchet_backup'@'127.0.0.1'") || !strings.Contains(grant, "SELECT, SHOW VIEW, TRIGGER, EVENT") ||
			(maria != strings.Contains(grant, "SHOW CREATE ROUTINE")) || (!maria != strings.Contains(grant, "SHOW_ROUTINE")) {
			t.Fatal("incorrect MySQL/MariaDB grants")
		}
	}
	if err := checkMySQLHosts("localhost\n%\n"); err == nil {
		t.Fatal("existing wildcard host accepted")
	}
	for _, tt := range []struct {
		kind, version string
		supported     bool
	}{
		{"postgres", "140000", true},
		{"postgres", "139999", false},
		{"mysql", "8.0.20", true},
		{"mysql", "8.0.19", false},
		{"mysql", "11.4.1-MariaDB", true},
		{"mysql", "10.11.3-MariaDB", false},
	} {
		if supportedDatabase(tt.kind, tt.version) != tt.supported {
			t.Errorf("incorrect version gate for %s %s", tt.kind, tt.version)
		}
	}
}

func TestS5_SET_5_S5_SET_6_PostgresLocalTrustAndRemoteRules(t *testing.T) {
	local := hbaRule{Type: "local", Database: []string{"all"}, User: []string{"all"}, Method: "trust"}
	remote := hbaRule{Type: "host", Database: []string{"all"}, User: []string{"all"}, Address: "0.0.0.0", Netmask: "0.0.0.0", Method: "md5"}
	loopback := hbaRule{Type: "host", Database: []string{"all"}, User: []string{"all"}, Address: "127.0.0.1", Netmask: "255.255.255.255", Method: "scram-sha-256"}
	reject := hbaRule{Type: "host", Database: []string{"all"}, User: []string{"watchet_backup"}, Address: "0.0.0.0", Netmask: "0.0.0.0", Method: "reject"}
	for _, tt := range []struct {
		rules                    []hbaRule
		withPassword, wantUnsafe bool
	}{
		{[]hbaRule{local, remote}, true, true},
		{[]hbaRule{local, remote}, false, false},
		{[]hbaRule{local, loopback}, true, false},
		{[]hbaRule{reject, remote}, true, false},
		{[]hbaRule{remote, reject}, true, true},
	} {
		if unsafeHBA(tt.rules, []string{"app"}, tt.withPassword) != tt.wantUnsafe {
			t.Errorf("unexpected HBA result for %+v", tt)
		}
	}
	if !localTrust([]hbaRule{local, remote}, []string{"app"}) {
		t.Fatal("official image's matching local trust rule was ignored")
	}
	remote.Method = "trust"
	if !unsafeHBA([]hbaRule{local, remote}, []string{"app"}, false) {
		t.Fatal("remote trust allowed even without a password")
	}
}

func TestS5_SET_9_S5_SET_14_YAMLAppendKeepsExistingText(t *testing.T) {
	original := []byte("# existing owner's comment\nsources:\n  - name: app\n    type: sqlite\n    path: /data/original.db\n")
	newSources := []backup.Source{{Name: "app", Type: "sqlite", Path: "/data/replacement.db"}, {Name: "extra", Type: "sqlite", Path: "/data/with space # tag.db"}}
	got, err := appendYAML(original, newSources, "")
	if err != nil || !bytes.HasPrefix(got, original) || bytes.Contains(got, []byte("replacement.db")) {
		t.Fatalf("unexpected YAML append: %v", err)
	}
	parsed, err := backup.ParseSources(bytes.NewReader(got), "")
	if err != nil || len(parsed) != 2 || parsed[1].Path != newSources[1].Path {
		t.Fatalf("round trip: %+v %v", parsed, err)
	}
	again, err := appendYAML(got, newSources, "")
	if err != nil || !bytes.Equal(again, got) {
		t.Fatal("rerun changed source definitions")
	}
}

func TestS5_PWD_1_S5_PWD_2_RepositoryPasswordLifecycle(t *testing.T) {
	var out bytes.Buffer
	etc := t.TempDir()
	options := Options{Etc: etc, TestMode: true, UID: 0, Now: func() time.Time { return time.Unix(1234, 0) }, Out: &out}
	input := strings.NewReader("")
	if err := options.ensurePassword(input, "", true); err != nil {
		t.Fatal(err)
	}
	password, err := os.ReadFile(filepath.Join(etc, "secrets", "restic.pw"))
	if err != nil || len(strings.TrimSpace(string(password))) != 43 || !strings.Contains(out.String(), strings.TrimSpace(string(password))) {
		t.Fatal("generated repository password was not printed and written as requested")
	}
	if _, err := os.Stat(filepath.Join(etc, "secrets", "restic.confirmed")); !os.IsNotExist(err) {
		t.Fatal("--yes unexpectedly confirmed the password")
	}
	if code := options.passwordCommand([]string{"--confirm"}); code != 0 {
		t.Fatalf("confirm exited %d", code)
	}
	confirmation, err := os.ReadFile(filepath.Join(etc, "secrets", "restic.confirmed"))
	if err != nil || strings.TrimSpace(string(confirmation)) != "1970-01-01T00:20:34Z" {
		t.Fatal("confirmation timestamp not stored")
	}
	file, err := os.Stat(filepath.Join(etc, "secrets", "restic.pw"))
	if err != nil || file.Mode().Perm() != 0o640 {
		t.Fatalf("repository secret mode %v", file)
	}
	options.UID = 1000
	if code := options.passwordCommand(nil); code != 1 {
		t.Fatalf("password command accepted non-root with code %d", code)
	}
}

func TestS5_PWD_3_RepositoryInitUsesProbeExitCode(t *testing.T) {
	for _, tt := range []struct {
		probe               int
		wantInit, wantError bool
	}{{0, false, false}, {10, true, false}, {12, false, true}} {
		var calls []string
		err := initializeRepository(t.Context(), func(_ context.Context, argv ...string) (int, error) {
			calls = append(calls, strings.Join(argv, " "))
			if argv[0] == "cat" {
				return tt.probe, nil
			}
			return 0, nil
		})
		if len(calls) == 0 || calls[0] != "cat config" || slicesContain(calls, "init") != tt.wantInit || (err != nil) != tt.wantError {
			t.Errorf("probe %d produced %v and %v", tt.probe, calls, err)
		}
	}
}

func TestS5_PWD_3_S5_PWD_4_SuppliedPasswordCorrectsLocalMismatch(t *testing.T) {
	etc := t.TempDir()
	o := Options{
		Options: backup.Options{Restic: "/fixture/restic", Etc: etc}, Etc: etc,
		TestMode: true, Now: func() time.Time { return time.Unix(1234, 0) },
	}
	const wrongPassword, suppliedValue = "old incorrect local fixture password", "repository fixture password from owner"
	if err := o.writeSecret("restic.pw", wrongPassword+"\n"); err != nil {
		t.Fatal(err)
	}
	suppliedPath := filepath.Join(etc, "user-supplied.fixture")
	if err := os.WriteFile(suppliedPath, []byte(suppliedValue+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var called int
	o.RunLocal = func(_ context.Context, command backup.LocalCommand) (int, error) {
		called++
		if strings.Contains(strings.Join(command.Argv, " ")+strings.Join(command.Env, " "), suppliedValue) {
			t.Fatal("repository password passed as a value")
		}
		if slicesContain(command.Env, "RESTIC_PASSWORD_FILE="+suppliedPath) {
			return 0, nil
		}
		return 12, nil
	}
	if err := o.initRepository(t.Context(), identity{}, suppliedPath); err != nil || called != 2 {
		t.Fatalf("correcting local password: %v, probes %d", err, called)
	}
	password, err := os.ReadFile(filepath.Join(etc, "secrets", "restic.pw"))
	if err != nil || strings.TrimSpace(string(password)) != suppliedValue {
		t.Fatal("verified repository password was not saved")
	}
}

// The CA file of agent.env reaches the hub for the identity and restic for the repository.
func TestS5_SET_1_S5_PWD_3_SetupUsesTheAgentCAFile(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const id = "01J00000000000000000000000"
		_, _ = fmt.Fprintf(w, `{"server_id":%q,"repo_url":%q}`, id, "https://"+r.Host+"/api/watchet/restic/"+id+"/")
	}))
	defer server.Close()
	etc := t.TempDir()
	const ca = "/etc/watchet-agent/ca.pem"
	config := "WATCHET_HUB_URL=" + server.URL + "\nWATCHET_AGENT_TOKEN=wta_" + strings.Repeat("x", 43) + "\nWATCHET_AGENT_CA_FILE=" + ca + "\n"
	if err := os.WriteFile(filepath.Join(etc, "agent.env"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var clientCA string
	var commands [][]string
	o := Options{
		Options: backup.Options{Restic: "/fixture/restic", Etc: etc}, Etc: etc, TestMode: true,
		HTTPClient: func(caFile string) (*http.Client, error) {
			clientCA = caFile
			return server.Client(), nil
		},
		RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
			commands = append(commands, command.Env)
			return 0, nil
		},
	}
	id, err := o.hubIdentity(t.Context())
	if err != nil || clientCA != ca {
		t.Fatalf("identity: %v, CA %q", err, clientCA)
	}
	if err := o.initRepository(t.Context(), id, ""); err != nil || len(commands) == 0 {
		t.Fatalf("init: %v, %d commands", err, len(commands))
	}
	for _, variables := range commands {
		if !slices.Contains(variables, "RESTIC_CACERT="+ca) {
			t.Fatal("restic does not trust the agent's CA file")
		}
	}
}

func TestS5_SET_8_SQLiteGroupPermissions(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "app.sqlite")
	for _, path := range []string{db, db + "-wal", db + "-shm"} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	options := Options{TestMode: true, Out: &out}
	_, err = options.sqliteAccess(t.Context(), sqliteItem(t, db), bufio.NewReader(strings.NewReader("")), flags{yes: true})
	if gid := info.Sys().(*syscall.Stat_t).Gid; gid == 0 {
		if err == nil || !strings.Contains(err.Error(), "group root") {
			t.Fatalf("root group was accepted: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]os.FileMode{db: 0o640, db + "-wal": 0o640, db + "-shm": 0o660, dir: 0o750} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("group mode of %s: %v %v", filepath.Base(path), info, err)
		}
	}
}

func slicesContain(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

type setupDocker struct {
	writes   []string
	adminOK  bool
	version  string
	denyList bool
}

func (*setupDocker) RunningContainers(context.Context) ([]docker.Container, error) {
	return []docker.Container{{Name: "db", Image: "registry.example/database/postgres:16", State: "running"}}, nil
}

func (*setupDocker) InspectConfig(context.Context, string) (docker.ContainerConfig, error) {
	return docker.ContainerConfig{Env: []string{"POSTGRES_USER=postgres"}, Labels: map[string]string{"com.docker.compose.service": "postgres"}}, nil
}

func (d *setupDocker) Exec(_ context.Context, _ string, argv, _ []string, in io.Reader, out, _ io.Writer) (int, error) {
	if argv[0] == "pg_dump" {
		_, _ = fmt.Fprintln(out, "fixture PostgreSQL 16.4")
		return 0, nil
	}
	value, _ := io.ReadAll(in)
	sql := strings.TrimSpace(string(value))
	if d.denyList && sql == postgresDatabases {
		return 1, nil
	}
	responses := map[string]string{
		postgresDatabases: "postgres\napp\n", postgresRLS: "public.private_entries", postgresLargeObjects: "2", "SHOW server_version_num;": d.version,
		postgresHBA: `[{"type":"local","database":["all"],"user_name":["all"],"auth_method":"trust"}]`,
	}
	if response, ok := responses[sql]; ok {
		_, _ = io.WriteString(out, response)
	} else if strings.Contains(sql, "pg_authid") {
		if len(d.writes) > 0 {
			_, _ = io.WriteString(out, "trust")
		}
	} else {
		d.writes = append(d.writes, sql)
		if !d.adminOK {
			return 1, nil
		}
	}
	return 0, nil
}

func TestS5_SET_1_S5_SET_10_S5_SET_11_S5_SET_12_S5_SET_13_S5_SET_14_S5_SET_19_SetupWorkflow(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/watchet/agent/self" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer wta_") {
			t.Error("agent identity not requested")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		const id = "01J00000000000000000000000"
		_, _ = fmt.Fprintf(w, `{"server_id":%q,"repo_url":%q}`, id, "https://"+r.Host+"/api/watchet/restic/"+id+"/")
	}))
	defer server.Close()
	etc := t.TempDir()
	config := "WATCHET_HUB_URL=" + server.URL + "\nWATCHET_AGENT_TOKEN=wta_" + strings.Repeat("x", 43) + "\n"
	if err := os.WriteFile(filepath.Join(etc, "agent.env"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	docker := &setupDocker{adminOK: true, version: "160004"}
	var commandCalls []string
	restic := filepath.Join(t.TempDir(), "restic")
	if err := os.WriteFile(restic, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	options := Options{
		Options: backup.Options{Restic: restic, Etc: etc, Cache: t.TempDir(), Self: "/fixture/watchet-agent"},
		Etc:     etc, UID: 1000, TestMode: true, Out: &out, Docker: docker, Now: func() time.Time { return time.Unix(1234, 0) },
		HTTPClient: func(string) (*http.Client, error) { return server.Client(), nil },
		RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
			args := strings.Join(command.Argv, " ")
			commandCalls = append(commandCalls, args)
			if strings.Contains(args, "dump-check") {
				_, _ = io.WriteString(command.Stdout, "PGDMPgenerated")
			}
			return 0, nil
		},
	}
	if code := Run(t.Context(), []string{"setup", "--yes", "--dry-run"}, strings.NewReader(""), options); code != 0 ||
		len(docker.writes) != 0 || len(commandCalls) != 0 || !strings.Contains(out.String(), "BYPASSRLS") || !strings.Contains(out.String(), "GRANT SELECT ON LARGE OBJECT %s TO watchet_backup") || strings.Contains(out.String(), "wta_") {
		t.Fatalf("dry run: exit %d, command count %d, SQL write count %d", code, len(commandCalls), len(docker.writes))
	}
	if _, err := os.Stat(filepath.Join(etc, "secrets")); !os.IsNotExist(err) {
		t.Fatal("dry run created secrets")
	}
	tooShort := filepath.Join(etc, "short.fixture")
	if err := os.WriteFile(tooShort, []byte("short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run(t.Context(), []string{"setup", "--yes", "--existing-user", "backup", "--password-file", tooShort}, strings.NewReader(""), options); code != 1 {
		t.Fatalf("short password exit %d", code)
	}
	docker.version = "130000"
	out.Reset()
	if code := Run(t.Context(), []string{"setup", "--yes", "--dry-run"}, strings.NewReader(""), options); code != 3 ||
		!strings.Contains(out.String(), "<password>") || !strings.Contains(out.String(), "--existing-user") || len(docker.writes) != 0 {
		t.Fatalf("unsupported server manual plan exit %d", code)
	}
	docker.version = "160004"
	passwordFile := filepath.Join(etc, "repository.fixture")
	const fixturePassword = "a fixture repository password"
	if err := os.WriteFile(passwordFile, []byte(fixturePassword+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	for range 2 {
		if code := Run(t.Context(), []string{"setup", "--yes", "--repo-password-file", passwordFile}, strings.NewReader(""), options); code != 0 {
			t.Fatalf("setup exit %d: %s", code, strings.ReplaceAll(out.String(), fixturePassword, "[redacted]"))
		}
	}
	if len(docker.writes) != 2 || strings.Contains(docker.writes[1], "CREATE ROLE") || strings.Contains(out.String(), fixturePassword) ||
		!strings.Contains(out.String(), "systemctl reload watchet-agent") || !strings.Contains(out.String(), "ok, 0.0 MB") {
		t.Fatal("setup did not repeat grants without rotating or printing the repository password")
	}
	data, err := os.ReadFile(filepath.Join(etc, "databases.yaml"))
	if err != nil || strings.Count(string(data), "- name:") != 1 || strings.Contains(string(data), "password_file") {
		t.Fatalf("unexpected local trust config: %v", err)
	}

	docker.denyList = true
	grants := len(docker.writes)
	out.Reset()
	if code := Run(t.Context(), []string{"setup", "--yes", "--dry-run"}, strings.NewReader(""), options); code != 3 ||
		!strings.Contains(out.String(), "<database>") || !strings.Contains(out.String(), "--database") {
		t.Fatalf("inaccessible server did not produce a manual plan (exit %d)", code)
	}
	out.Reset()
	commandCalls = nil
	if code := Run(t.Context(), []string{
		"setup", "--yes", "--existing-user", "manual_backup", "--password-file", passwordFile,
		"--database", "ledger", "--database", "shop",
	}, strings.NewReader(""), options); code != 0 {
		t.Fatalf("manual setup exit %d", code)
	}
	if len(docker.writes) != grants || !slices.ContainsFunc(commandCalls, func(s string) bool { return strings.Contains(s, "dbname='ledger'") }) ||
		!slices.ContainsFunc(commandCalls, func(s string) bool { return strings.Contains(s, "dbname='shop'") }) {
		t.Fatal("manual setup did not test both requested databases with the existing user")
	}
}

// A server set up before gets an empty repository on the hub initialized with the password it has, also when a rerun
// finds no database it can reach (S5-SET-14, S14-TGT-13).
func TestS5_SET_14_S14_TGT_13_RerunInitializesAnEmptyRepository(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const id = "01J00000000000000000000000"
		_, _ = fmt.Fprintf(w, `{"server_id":%q,"repo_url":%q}`, id, "https://"+r.Host+"/api/watchet/restic/"+id+"/")
	}))
	defer server.Close()
	const password = "the password this server already has"
	for _, tc := range []struct {
		name     string
		docker   Docker
		wantCode int
	}{
		{"reachable database", &setupDocker{adminOK: true, version: "160004"}, 0},
		{"no admin access", &setupDocker{version: "160004", denyList: true}, 3},
		{"no database found", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			etc := t.TempDir()
			restic := filepath.Join(etc, "restic")
			var out bytes.Buffer
			var calls []string
			o := Options{
				Options: backup.Options{Restic: restic, Etc: etc, Cache: t.TempDir(), Self: "/fixture/watchet-agent"},
				Etc:     etc, UID: 1000, TestMode: true, Out: &out, Docker: tc.docker, Now: func() time.Time { return time.Unix(1234, 0) },
				HTTPClient: func(string) (*http.Client, error) { return server.Client(), nil },
				RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
					args := strings.Join(command.Argv, " ")
					switch {
					case strings.Contains(args, "dump-check"):
						_, _ = io.WriteString(command.Stdout, "PGDMPgenerated")
					case strings.HasSuffix(args, "cat config"):
						if !slices.Contains(command.Env, "RESTIC_PASSWORD_FILE="+filepath.Join(etc, "secrets", "restic.pw")) {
							t.Error("restic does not use the server's password")
						}
						if !slices.Contains(calls, "init") {
							return 10, nil
						}
					case strings.HasSuffix(args, "init"):
						calls = append(calls, "init")
					}
					return 0, nil
				},
			}
			if err := o.writeSecret("restic.pw", password+"\n"); err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string]string{
				"restic":         "",
				"agent.env":      "WATCHET_HUB_URL=" + server.URL + "\nWATCHET_AGENT_TOKEN=wta_" + strings.Repeat("x", 43) + "\n",
				"databases.yaml": "sources:\n  - name: app\n    type: postgres\n    docker: db\n    database: app\n    user: watchet_backup\n",
			} {
				if err := os.WriteFile(filepath.Join(etc, name), []byte(data), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if code := Run(t.Context(), []string{"setup", "--yes", "--dry-run"}, strings.NewReader(""), o); len(calls) != 0 {
				t.Fatalf("a dry run (exit %d) initialized the repository", code)
			}
			if code := Run(t.Context(), []string{"setup", "--yes"}, strings.NewReader(""), o); code != tc.wantCode {
				t.Fatalf("setup exit %d, want %d: %s", code, tc.wantCode, out.String())
			}
			if len(calls) != 1 {
				t.Fatalf("setup initialized the repository %d times: %s", len(calls), out.String())
			}
			if saved, err := os.ReadFile(filepath.Join(etc, "secrets", "restic.pw")); err != nil || string(saved) != password+"\n" {
				t.Fatalf("the repository password changed: %v", err)
			}
		})
	}
}

func TestS5_SET_12_TestDumpKeepsRootArtifactsOutsideAgentCache(t *testing.T) {
	tools, cache, other := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Symlink(other, filepath.Join(cache, "tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tools, "pg_dump"), []byte("#!/bin/sh\nprintf 'pg_dump fixture\\n'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var path string
	options := Options{
		Options: backup.Options{Cache: cache, Search: tools, Self: "watchet-agent"}, TestMode: true,
		Out: io.Discard, Now: time.Now,
		RunLocal: func(_ context.Context, cmd backup.LocalCommand) (int, error) {
			for _, env := range cmd.Env {
				if value, ok := strings.CutPrefix(env, "PGPASSFILE="); ok {
					path = value
				}
			}
			return 0, nil
		},
	}
	source := backup.Source{Name: "fixture", Type: "postgres", Host: "localhost", Port: 5432, Database: "fixture", User: "watchet_backup"}
	if !options.testDump(t.Context(), source) || path == "" || strings.HasPrefix(path, cache+"/") {
		t.Fatal("setup did not isolate the dump file from the agent-owned cache")
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("test dump left its temporary directory behind")
	}
}

func TestS5_SET_2_S5_SET_4_S5_SET_9_PostgresSocketPorts(t *testing.T) {
	dir := t.TempDir()
	for _, port := range []string{"5432", "5544"} {
		listener, err := net.Listen("unix", filepath.Join(dir, ".s.PGSQL."+port))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
	}
	if err := os.WriteFile(filepath.Join(dir, ".s.PGSQL.6543"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	servers := postgresSocketServers(dir)
	if len(servers) != 2 || servers[0].key() != "host-postgres" || servers[1].key() != "host-postgres-5544" {
		t.Fatalf("socket discovery did not separate the two clusters: %+v", servers)
	}
	var argv []string
	o := Options{TestMode: true, RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
		argv = command.Argv
		return 0, nil
	}}
	if _, err := o.query(t.Context(), servers[1], "fixture", "SELECT 1;"); err != nil ||
		!strings.HasSuffix(strings.Join(argv, " "), "-h "+dir+" -p 5544") {
		t.Fatalf("admin client did not select the socket port: %v (%v)", argv, err)
	}
	secrets := t.TempDir()
	source := backup.Source{
		Name: "fixture", Type: "postgres", Socket: dir, Port: 5544, Database: "fixture",
		PasswordFile: filepath.Join(secrets, servers[1].key()+".pw"),
	}
	yaml, err := appendYAML(nil, []backup.Source{source}, secrets)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := backup.ParseSources(bytes.NewReader(yaml), secrets)
	if err != nil || len(sources) != 1 || sources[0].Error != "" || sources[0].Port != 5544 {
		t.Fatalf("generated YAML lost the socket port: %+v (%v)", sources, err)
	}
}

func TestS5_SET_4_NoForeignSearchPathForTheSuperuser(t *testing.T) {
	var env []string
	o := Options{TestMode: true, RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
		env = command.Env
		return 0, nil
	}}
	for _, sql := range []string{postgresRLS, postgresGrant([]string{"shop"}, true, false, false, "secret")} {
		if _, err := o.query(t.Context(), databaseServer{Kind: "postgres"}, "shop", sql); err != nil || !slices.Contains(env, "PGOPTIONS=-c search_path=pg_catalog") {
			t.Fatalf("psql runs as the superuser on the database's own search path: %v (%v)", env, err)
		}
	}
}

// A site's dotenv file may name any port; what listens there must not get the password of the real server.
func TestS5_SET_9_AnotherMySQLPortIsAnotherServer(t *testing.T) {
	var out bytes.Buffer
	o := Options{TestMode: true, Out: &out, Etc: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	o.RunLocal = func(_ context.Context, command backup.LocalCommand) (int, error) {
		if !slices.Contains(command.Argv, "--socket=/fixture.sock") {
			t.Errorf("setup used its admin access elsewhere: %v", command.Argv)
		}
		sql, err := io.ReadAll(command.Stdin)
		if err == nil && strings.Contains(string(sql), "VERSION()") {
			_, err = io.WriteString(command.Stdout, "8.4.0\n")
		}
		return 0, err
	}
	if err := os.MkdirAll(o.secretDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	source, issue := applicationSource(map[string]string{
		"DB_CONNECTION": "mysql", "DB_HOST": "127.0.0.1", "DB_PORT": "3307", "DB_DATABASE": "blog",
	}, "/srv/blog", nil)
	if issue != "" {
		t.Fatal(issue)
	}
	source.Name = "blog"
	owned := backup.Source{Name: "shop", Type: "mysql", Database: "shop", Socket: "/fixture.sock", Port: 3306}
	completed, _, status := o.configure(t.Context(), bufio.NewReader(strings.NewReader("")), []candidate{
		{source: owned, server: databaseServer{Kind: "mysql", Socket: "/fixture.sock"}},
		{source: source, server: databaseServer{Kind: "mysql", Port: source.Port, Manual: true}},
	}, []int{0, 1}, flags{yes: true}, "")
	path := filepath.Join(o.secretDir(), "host-mysql.pw")
	if status != 3 || len(completed) != 1 || completed[0].Name != "shop" || completed[0].PasswordFile != path {
		t.Fatalf("status %d, configured %+v\n%s", status, completed, out.String())
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(o.secretDir(), "host-mysql-3307.pw"))
	if err != nil || bytes.Equal(first, second) {
		t.Fatalf("the other port got the same password (%v)", err)
	}
	if text := out.String(); strings.Contains(text, "--socket") || !strings.Contains(text, "-P 3307") {
		t.Fatalf("the printed steps change another server:\n%s", text)
	}
}

func TestS5_SET_9_S5_SET_14_RotateLeavesTheOtherServersFile(t *testing.T) {
	o := Options{TestMode: true, Out: io.Discard, Etc: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	if o.writeSecret("host-mysql.pw", "new\n") != nil || o.writeSecret("host-mysql-3306.pw", "other\n") != nil {
		t.Fatal("cannot write")
	}
	entry := func(name, host, file string) backup.Source {
		return backup.Source{
			Name: name, Type: "mysql", Database: name, Host: host, Port: 3306, User: backupUser,
			PasswordFile: filepath.Join(o.secretDir(), file),
		}
	}
	shop := entry("shop", "", "host-mysql.pw")
	_, status := o.keepEntries([]backup.Source{shop}, flags{rotate: true, previous: []backup.Source{shop, entry("blog", "127.0.0.1", "host-mysql-3306.pw")}})
	value, _ := os.ReadFile(filepath.Join(o.secretDir(), "host-mysql-3306.pw"))
	if status != 0 || string(value) != "other\n" {
		t.Fatalf("status %d, the other server's file holds %q", status, value)
	}
}

func TestS5_SET_11_SuppliedPasswordStaysWithItsServer(t *testing.T) {
	o := Options{Etc: "/etc/fixture"}
	own, foreign := databaseServer{Kind: "mysql", Socket: "/fixture.sock"}, databaseServer{Kind: "mysql", Port: 3307}
	for _, tc := range []struct {
		server databaseServer
		file   string
		manual int
		want   bool
	}{
		{own, "/etc/fixture/secrets/host-mysql.pw", 2, true},
		{foreign, "/etc/fixture/secrets/host-mysql.pw", 1, false},
		{foreign, "/etc/fixture/secrets/host-mysql-3307.pw", 2, true},
		{foreign, "/root/password", 2, false},
		{foreign, "/root/password", 1, true},
	} {
		if got := o.accepts(tc.server, tc.file, tc.manual); got != tc.want {
			t.Errorf("%s gets %s = %v, want %v", tc.server.key(), tc.file, got, tc.want)
		}
	}
}

func TestS5_SET_16_RootReadsAndLeavesNothingInTheAgentCache(t *testing.T) {
	cache := t.TempDir()
	o := Options{Options: backup.Options{Cache: cache}, TestMode: true}
	o.RunLocal = func(_ context.Context, command backup.LocalCommand) (int, error) {
		for _, assignment := range command.Env {
			if strings.HasPrefix(assignment, "HOME=") && assignment != "HOME="+backup.NoHome {
				t.Errorf("%q runs with %s", command.Argv, assignment)
			}
		}
		return 0, nil
	}
	for _, kind := range []string{"mysql", "postgres"} {
		if _, err := o.query(t.Context(), databaseServer{Kind: kind}, "", "SELECT 1;"); err != nil {
			t.Fatal(err)
		}
	}
	restic := filepath.Join(cache, "restic")
	if err := os.MkdirAll(filepath.Join(restic, "repository"), 0o700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(restic)
	if err != nil {
		t.Fatal(err)
	}
	uid := info.Sys().(*syscall.Stat_t).Uid
	if err := dropCacheUnlessOwned(restic, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(restic); err != nil {
		t.Fatalf("the service's own cache was removed: %v", err)
	}
	if err := dropCacheUnlessOwned(restic, uid+1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(restic); !os.IsNotExist(err) {
		t.Fatalf("a cache of another user was kept: %v", err)
	}
}

func TestS8_BAK_1_SetupStopsBeforeQuestionsWhenResticIsMissing(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const id = "01J00000000000000000000000"
		_, _ = fmt.Fprintf(w, `{"server_id":%q,"repo_url":%q}`, id, "https://"+r.Host+"/api/watchet/restic/"+id+"/")
	}))
	defer server.Close()
	etc := t.TempDir()
	config := "WATCHET_HUB_URL=" + server.URL + "\nWATCHET_AGENT_TOKEN=wta_" + strings.Repeat("x", 43) + "\n"
	if err := os.WriteFile(filepath.Join(etc, "agent.env"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	docker := &setupDocker{adminOK: true, version: "160004"}
	var commands int
	options := Options{
		Options:      backup.Options{Restic: filepath.Join(t.TempDir(), "restic"), Etc: etc, Cache: t.TempDir()},
		AgentVersion: "1.2.3",
		Etc:          etc, UID: 1000, TestMode: true, Out: &out, Docker: docker, Now: func() time.Time { return time.Unix(1234, 0) },
		HTTPClient: func(string) (*http.Client, error) { return server.Client(), nil },
		RunLocal: func(context.Context, backup.LocalCommand) (int, error) {
			commands++
			return 127, nil
		},
	}
	code := Run(t.Context(), []string{"setup", "--yes"}, strings.NewReader(""), options)
	want := "Rerun the agent installer with --backup:\n  curl -fsSL '" + release.Repository + "/releases/download/v1.2.3/install-agent.sh' | sudo sh -s -- --backup"
	if code != 1 || commands != 0 || len(docker.writes) != 0 || !strings.Contains(out.String(), want) {
		t.Fatalf("exit %d, %d commands, %d SQL writes, output:\n%s", code, commands, len(docker.writes), out.String())
	}
}

type versionDocker struct{ version string }

func (d versionDocker) Exec(_ context.Context, _ string, _, _ []string, in io.Reader, out, _ io.Writer) (int, error) {
	value, _ := io.ReadAll(in)
	if strings.TrimSpace(string(value)) == "SELECT VERSION();" {
		_, _ = io.WriteString(out, d.version)
	}
	return 0, nil
}

func (versionDocker) RunningContainers(context.Context) ([]docker.Container, error) { return nil, nil }

func (versionDocker) InspectConfig(context.Context, string) (docker.ContainerConfig, error) {
	return docker.ContainerConfig{}, nil
}

func TestS5_SET_4_MySQLGrantFollowsServerVersionNotEnv(t *testing.T) {
	// A MySQL image may carry MARIADB_ROOT_PASSWORD too (shared compose files); the server's own
	// VERSION() decides the privilege name, because MySQL rejects MariaDB's SHOW CREATE ROUTINE.
	env := map[string]string{"MYSQL_ROOT_PASSWORD": "fixture", "MARIADB_ROOT_PASSWORD": "fixture"}
	for _, tt := range []struct{ version, want string }{
		{"8.4.3", "SHOW_ROUTINE"},
		{"11.4.2-MariaDB-ubu2404", "SHOW CREATE ROUTINE"},
	} {
		etc := t.TempDir()
		o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Docker: versionDocker{tt.version}}
		plan := o.planMySQL(t.Context(), databaseServer{Kind: "mysql", Container: "db", Env: env}, false, flags{})
		if plan.Manual || !strings.Contains(plan.SQL, tt.want) {
			t.Errorf("version %s: manual=%v SQL:\n%s", tt.version, plan.Manual, plan.SQL)
		}
	}
}

func TestS5_SET_4_ManualPlanPrintsReadyCommandsAndKeepsPassword(t *testing.T) {
	etc := t.TempDir()
	var out bytes.Buffer
	o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out}
	server := databaseServer{Kind: "mysql", Container: "shop-db", Env: map[string]string{}}
	plan := grantPlan{SQL: mysqlGrant(false, false, true, "<password>"), Issue: errAdmin.Error(), Password: "<password>", Manual: true}
	var passwords []string
	for range 2 {
		out.Reset()
		o.printManual(server, nil, plan, false)
		pw, err := os.ReadFile(filepath.Join(etc, "secrets", "docker-shop-db.pw"))
		if err != nil {
			t.Fatal(err)
		}
		passwords = append(passwords, strings.TrimSpace(string(pw)))
	}
	sql, err := os.ReadFile(filepath.Join(etc, "secrets", "docker-shop-db.sql"))
	if err != nil || passwords[0] == "" || passwords[0] != passwords[1] || !strings.Contains(string(sql), "'"+passwords[0]+"'") {
		t.Fatalf("password changed on rerun or missing from SQL: %v", err)
	}
	text := out.String()
	for _, want := range []string{
		"\n# 2. Copy the prepared SQL into the container\nsudo docker cp " + filepath.Join(etc, "secrets", "docker-shop-db.sql") + " shop-db:/tmp/watchet-grant.sql\n",
		"\nsudo docker exec -it shop-db sh -c 'mysql -uroot -p < /tmp/watchet-grant.sql && rm /tmp/watchet-grant.sql'\n",
		"\n# 4. Finish the setup\nsudo watchet-agent backup setup --existing-user watchet_backup --password-file " + filepath.Join(etc, "secrets", "docker-shop-db.pw") + "\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, passwords[0]) || strings.Contains(text, "<password>") || strings.Contains(text, "<f>") {
		t.Errorf("output prints the password or a placeholder:\n%s", text)
	}
}

type deniedDocker struct{ versionDocker }

func (deniedDocker) Exec(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
	return 1, nil
}

func TestS5_SET_4_FinishingManualSetupRemovesGrantSQL(t *testing.T) {
	etc := t.TempDir()
	o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: io.Discard, Docker: deniedDocker{}}
	server := databaseServer{Kind: "mysql", Container: "shop-db", Env: map[string]string{}}
	sqlPath := filepath.Join(etc, "secrets", "docker-shop-db.sql")
	o.printManual(server, nil, grantPlan{SQL: mysqlGrant(false, false, false, "<password>"), Password: "<password>", Manual: true}, false)
	if _, err := os.Stat(sqlPath); err != nil {
		t.Fatalf("manual plan did not save the grant SQL: %v", err)
	}
	opts := flags{existing: backupUser}
	sources := []backup.Source{{Name: "shop", Database: "shop"}}
	for range 2 {
		done, code := o.configureDatabase(t.Context(), server, sources, opts, "fixture-password-value")
		if code != 0 || len(done) != 1 || done[0].User != backupUser {
			t.Fatalf("finish exit %d, sources %v", code, done)
		}
	}
	if _, err := os.Stat(sqlPath); !os.IsNotExist(err) {
		t.Fatalf("grant SQL with the password stayed on disk: %v", err)
	}
}

type imageEnvDocker struct{ deniedDocker }

func (imageEnvDocker) RunningContainers(context.Context) ([]docker.Container, error) {
	return []docker.Container{{Name: "shop-db", Image: "mysql:8.4"}}, nil
}

func (imageEnvDocker) InspectConfig(context.Context, string) (docker.ContainerConfig, error) {
	return docker.ContainerConfig{Env: []string{"MYSQL_RANDOM_ROOT_PASSWORD=yes", "MYSQL_DATABASE=shop"}}, nil
}

func TestS5_SET_4_NoAdminUsesImageDatabaseInReadyCommands(t *testing.T) {
	etc := t.TempDir()
	var out bytes.Buffer
	o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out, Docker: imageEnvDocker{}}
	found := o.discover(t.Context(), flags{}, nil)
	if len(found) != 1 || found[0].source.Database != "shop" {
		t.Fatalf("discovered %+v", found)
	}
	if _, code := o.configureDatabase(t.Context(), found[0].server, []backup.Source{found[0].source}, flags{}, ""); code != 3 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	text := out.String()
	finish := "sudo watchet-agent backup setup --existing-user watchet_backup --password-file " +
		filepath.Join(etc, "secrets", "docker-shop-db.pw") + " --database shop\n"
	if !strings.Contains(text, finish) || strings.Contains(text, "<database>") || strings.Contains(text, "DATABASE_NAME") {
		t.Fatalf("output lacks the image database or holds a placeholder:\n%s", text)
	}
}

// existingUserDocker is a MySQL 8.4 server reachable as admin where watchet_backup already exists.
type existingUserDocker struct{ versionDocker }

func (existingUserDocker) Exec(_ context.Context, _ string, _, _ []string, in io.Reader, out, _ io.Writer) (int, error) {
	value, _ := io.ReadAll(in)
	answer := "localhost"
	if strings.TrimSpace(string(value)) == "SELECT VERSION();" {
		answer = "8.4.3"
	}
	_, _ = io.WriteString(out, answer)
	return 0, nil
}

func TestS5_SET_14_LostPasswordAsksForRotateWithoutWritingOne(t *testing.T) {
	etc := t.TempDir()
	var out bytes.Buffer
	o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out, Docker: existingUserDocker{}}
	server := databaseServer{Kind: "mysql", Container: "shared-db", Env: map[string]string{"MYSQL_ROOT_PASSWORD": "fixture"}}
	sources := []backup.Source{{Name: "shop", Type: "mysql", Database: "shop", Docker: "shared-db"}}
	for range 2 {
		if _, code := o.configureDatabase(t.Context(), server, sources, flags{}, ""); code != 3 {
			t.Fatalf("exit %d:\n%s", code, out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(etc, "secrets", "docker-shared-db.pw")); !os.IsNotExist(err) {
		t.Fatalf("setup saved a password the existing user does not have: %v", err)
	}
	if !strings.Contains(out.String(), "\nsudo watchet-agent backup setup --rotate\n") {
		t.Fatalf("output lacks the --rotate command:\n%s", out.String())
	}
}

// databases.yaml keeps an existing entry byte for byte, so new credentials must reach the file the entry names. Only
// what the agent will use after the setup may be called configured.
func TestS5_SET_9_S5_SET_14_NewCredentialsReachExistingEntries(t *testing.T) {
	const rotated, supplied = "rotated", "supplied-fixture"
	for name, tc := range map[string]struct {
		opts       flags
		user, file string
		other      string // the password file of another server's entry
		want       string // what the entry's file holds afterwards; "" for unchanged
		manual     bool
	}{
		"rotate":                         {opts: flags{rotate: true}, user: backupUser, file: "app.pw", want: rotated},
		"supplied user":                  {opts: flags{existing: backupUser}, user: backupUser, file: "app.pw", want: supplied},
		"plain rerun":                    {user: "own_user", file: "app.pw"},
		"rotate, own user":               {opts: flags{rotate: true}, user: "own_user", file: "app.pw", manual: true},
		"supplied user, own user":        {opts: flags{existing: backupUser}, user: "own_user", file: "app.pw", manual: true},
		"rotate, file of another server": {opts: flags{rotate: true}, user: backupUser, file: "app.pw", other: "app.pw", manual: true},
		"rotate, repository password":    {opts: flags{rotate: true}, user: backupUser, file: "restic.pw", manual: true},
	} {
		t.Run(name, func(t *testing.T) {
			etc := t.TempDir()
			secrets := filepath.Join(etc, "secrets")
			var out bytes.Buffer
			o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out, Docker: existingUserDocker{}}
			server := databaseServer{Kind: "mysql", Container: "shared-db", Env: map[string]string{"MYSQL_ROOT_PASSWORD": "fixture"}}
			if tc.opts.existing != "" {
				o.Docker, server.Manual = deniedDocker{}, true
			}
			for _, file := range []string{tc.file, "docker-shared-db.pw"} {
				if err := o.writeSecret(file, "old-fixture\n"); err != nil {
					t.Fatal(err)
				}
			}
			entry := func(name, docker, user, file string) backup.Source {
				return backup.Source{Name: name, Type: "mysql", Database: name, Docker: docker, Port: 3306, User: user, PasswordFile: filepath.Join(secrets, file)}
			}
			shop := entry("shop", "shared-db", tc.user, tc.file)
			tc.opts.previous = []backup.Source{shop}
			if tc.other != "" {
				tc.opts.previous = append(tc.opts.previous, entry("blog", "other-db", backupUser, tc.other))
			}
			completed, _, code := o.configure(t.Context(), nil, []candidate{{source: shop, server: server}}, []int{0}, tc.opts, supplied)
			current, err := os.ReadFile(filepath.Join(secrets, "docker-shared-db.pw"))
			if err != nil {
				t.Fatal(err)
			}
			want := "old-fixture\n"
			switch tc.want {
			case rotated:
				if want = string(current); want == "old-fixture\n" {
					t.Fatal("the password was not rotated")
				}
			case supplied:
				want = supplied + "\n"
			}
			if held, err := os.ReadFile(shop.PasswordFile); err != nil || string(held) != want {
				t.Errorf("the entry's password file holds %q, want %q (%v)", held, want, err)
			}
			lines := "    user: 'watchet_backup'\n    password_file: '" + filepath.Join(secrets, "docker-shared-db.pw") + "'\n"
			if tc.manual {
				if code != 3 || len(completed) != 0 || !strings.Contains(out.String(), lines) {
					t.Fatalf("exit %d, configured %+v, output:\n%s", code, completed, out.String())
				}
			} else if code != 0 || len(completed) != 1 || completed[0] != shop || out.Len() != 0 {
				t.Fatalf("exit %d, configured %+v, output:\n%s", code, completed, out.String())
			}
		})
	}
}

func TestS5_SET_4_ManualMySQLSQLSetsThePassword(t *testing.T) {
	etc := t.TempDir()
	o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Docker: deniedDocker{}}
	plan := o.planMySQL(t.Context(), databaseServer{Kind: "mysql", Container: "db", Env: map[string]string{}}, false, flags{})
	if !plan.Manual || !strings.Contains(plan.SQL, "ALTER USER 'watchet_backup'@'localhost' IDENTIFIED BY '<password>';") {
		t.Fatalf("manual SQL leaves an existing user's password unchanged:\n%s", plan.SQL)
	}
}

func TestS8_BAK_1_NonReleaseAgentOnlyAdvises(t *testing.T) {
	for _, version := range []string{"", "dev", "1.2.3-4-gabc1234"} {
		got := resticMissing("/r", version)
		if got != "restic is not installed at /r. Rerun the agent installer with --backup." {
			t.Errorf("agent %s: %q", version, got)
		}
	}
}

// runPrinted runs every printed command line with fake sudo, psql, docker and watchet-agent, which record their
// arguments one per line, and returns that record. Command substitution would create the file "injected".
func runPrinted(t *testing.T, text string) []string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	record := filepath.Join(dir, "args")
	scripts := map[string]string{"sudo": "#!/bin/sh\nif [ \"$1\" = -u ]; then shift 2; fi\nexec \"$@\"\n"}
	for _, name := range []string{"psql", "docker", "mysql", "watchet-agent"} {
		scripts[name] = "#!/bin/sh\nprintf '%s\\n' \"$(basename \"$0\")\" \"$@\" >> \"$ARGS\"\n"
	}
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for line := range strings.Lines(text) {
		if !strings.HasPrefix(line, "sudo ") {
			continue
		}
		command := exec.Command("sh", "-c", line)
		command.Dir = dir
		command.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "ARGS=" + record}
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("printed command %q failed: %v %s", line, err, output)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "injected")); !os.IsNotExist(err) {
		t.Fatalf("a printed command ran a substitution from a discovered value:\n%s", text)
	}
	value, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(value), "\n"), "\n")
}

func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// laravelProject writes a Laravel project with the given dotenv text and a database directory holding files.
func laravelProject(t *testing.T, name, env string, files ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(dir, "database"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(dir, "database", file), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestS5_SET_4_S5_SET_10_ManualCommandsQuoteDiscoveredValues(t *testing.T) {
	plan := grantPlan{SQL: postgresGrant([]string{"app"}, false, false, false, "<password>"), Password: "<password>", Manual: true, Issue: errAdmin.Error()}
	t.Run("laravel", func(t *testing.T) {
		etc := t.TempDir()
		database := `shop$(touch injected)'x`
		project := laravelProject(t, "app", "DB_CONNECTION=pgsql\nDB_HOST=127.0.0.1\nDB_PORT=5433\nDB_DATABASE=\""+database+"\"\n")
		var out bytes.Buffer
		o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out}
		found := slices.DeleteFunc(o.discover(t.Context(), flags{laravel: directories{project}}, nil), func(item candidate) bool { return item.source.Port != 5433 })
		if len(found) != 1 || found[0].source.Database != database || !found[0].server.Manual {
			t.Fatalf("discovered %+v", found)
		}
		o.printManual(found[0].server, []backup.Source{found[0].source}, plan, false)
		args := runPrinted(t, out.String())
		if argAfter(args, "-h") != "127.0.0.1" || argAfter(args, "-p") != "5433" || argAfter(args, "--database") != database {
			t.Fatalf("printed commands passed %q:\n%s", args, out.String())
		}
	})
	t.Run("container", func(t *testing.T) {
		etc := t.TempDir()
		user, database := `post'gres $(touch injected)`, `it's`
		var out bytes.Buffer
		o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out}
		server := databaseServer{Kind: "postgres", Container: "db", Env: map[string]string{"POSTGRES_USER": user}, Manual: true}
		o.printManual(server, []backup.Source{{Type: "postgres", Database: database, Docker: "db"}}, plan, false)
		args := runPrinted(t, out.String())
		if argAfter(args, "-U") != user || argAfter(args, "--database") != database {
			t.Fatalf("printed commands passed %q:\n%s", args, out.String())
		}
	})
}

type controlDocker struct{ deniedDocker }

func (controlDocker) RunningContainers(context.Context) ([]docker.Container, error) {
	return []docker.Container{{Name: "pg", Image: "postgres:16"}, {Name: "shop-db", Image: "mysql:8.4"}}, nil
}

func (controlDocker) InspectConfig(_ context.Context, name string) (docker.ContainerConfig, error) {
	if name == "pg" {
		return docker.ContainerConfig{Env: []string{"POSTGRES_USER=post\x1b]0;x\x07gres"}}, nil
	}
	return docker.ContainerConfig{Env: []string{"MYSQL_DATABASE=sh\x1b[2Jop"}}, nil
}

func TestS5_SET_2_SkipsNamesWithControlCharacters(t *testing.T) {
	etc := t.TempDir()
	dirs := directories{
		laravelProject(t, "mysql", "DB_CONNECTION=mysql\nDB_HOST=127.0.0.1\nDB_DATABASE=\"app\x1b[2J\"\n"),
		laravelProject(t, "sqlite", "DB_CONNECTION=sqlite\nDB_DATABASE=\"database/a\x1b[2J.sqlite\"\n", "a\x1b[2J.sqlite"),
	}
	var out bytes.Buffer
	o := Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: &out, Docker: controlDocker{}}
	for _, item := range o.discover(t.Context(), flags{laravel: dirs}, nil) {
		if item.server.Container != "" || strings.ContainsRune(item.source.Database+item.source.Path, '\x1b') {
			t.Errorf("candidate kept: %+v", item.source)
		}
	}
	text := out.String()
	if strings.ContainsRune(text, '\x1b') || strings.Count(text, "non-printable characters") != 4 {
		t.Fatalf("notes for the skipped candidates:\n%q", text)
	}
}

func TestS5_SET_8_SQLiteFromEnvStaysInsideItsProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.sqlite")
	if err := os.WriteFile(outside, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := laravelProject(t, "link", "DB_CONNECTION=sqlite\nDB_DATABASE=database/link.sqlite\n")
	if err := os.Symlink(outside, filepath.Join(link, "database", "link.sqlite")); err != nil {
		t.Fatal(err)
	}
	dirs := directories{
		laravelProject(t, "absolute", "DB_CONNECTION=sqlite\nDB_DATABASE="+outside+"\n"),
		link,
		laravelProject(t, "inside", "DB_CONNECTION=sqlite\n", "database.sqlite"),
	}
	var out bytes.Buffer
	var paths []string
	for _, item := range (Options{TestMode: true, Out: &out}).discover(t.Context(), flags{laravel: dirs}, nil) {
		if item.source.Type == "sqlite" {
			paths = append(paths, item.source.Path)
		}
	}
	if len(paths) != 1 || paths[0] != filepath.Join(dirs[2], "database", "database.sqlite") {
		t.Fatalf("SQLite candidates %q, notes:\n%s", paths, out.String())
	}
	if strings.Count(out.String(), "outside the project") != 2 {
		t.Fatalf("notes for the skipped SQLite files:\n%s", out.String())
	}
}

func TestS5_SET_8_SQLiteGroupJoinsLast(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "app.sqlite")
	if err := os.WriteFile(db, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), db+"-wal"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	if info.Sys().(*syscall.Stat_t).Gid == 0 {
		t.Skip("temporary files belong to group root")
	}
	var out bytes.Buffer
	if _, err := (Options{TestMode: true, Out: &out}).sqliteAccess(t.Context(), sqliteItem(t, db), bufio.NewReader(strings.NewReader("")), flags{yes: true}); err == nil {
		t.Fatal("a failed grant was accepted")
	}
	if strings.Contains(out.String(), "usermod") {
		t.Fatalf("group membership added before the grants succeeded:\n%s", out.String())
	}
	assertMode(t, db, 0o600)
}

func TestS5_SET_8_GroupAllowlist(t *testing.T) {
	for _, tt := range []struct {
		name         string
		gid          uint32
		ownerPrimary bool
		confirm      bool
		refused      string
	}{
		{"root", 0, true, false, "group root"},
		{"shadow", 42, true, false, "privileged group"},
		{"docker", 985, false, false, "privileged group"},
		{"deploy", 1001, true, false, ""},
		{"www-data", 33, false, false, ""},
		{"nginx", 101, false, false, ""},
		{"apache", 48, false, false, ""},
		{"http", 33, false, false, ""},
		{"ssl-cert", 110, false, true, ""},
		{"deploy", 1001, false, true, ""},
	} {
		confirm, err := sqliteGroupCheck(tt.gid, tt.name, tt.ownerPrimary)
		if tt.refused != "" && (err == nil || !strings.Contains(err.Error(), tt.refused)) || tt.refused == "" && (err != nil || confirm != tt.confirm) {
			t.Errorf("%s (owner's primary %v): confirm %v, %v", tt.name, tt.ownerPrimary, confirm, err)
		}
	}
}

func TestS5_SET_8_OtherGroupNeedsTypedName(t *testing.T) {
	for _, tt := range []struct {
		answer   string
		confirm  bool
		yes      bool
		accepted bool
		note     string
	}{
		{"ssl-cert\n", true, false, true, "Type the group name ssl-cert"},
		{"y\n", true, false, false, "Type the group name ssl-cert"},
		{"SSL-CERT\n", true, false, false, "Type the group name ssl-cert"},
		{"", true, true, false, ""},
		{"y\n", false, false, true, "[y/N]"},
		{"", false, true, true, ""},
	} {
		var out bytes.Buffer
		err := Options{Out: &out}.confirmSQLite(bufio.NewReader(strings.NewReader(tt.answer)), "ssl-cert", tt.confirm, tt.yes)
		if (err == nil) != tt.accepted || !strings.Contains(out.String(), tt.note) {
			t.Errorf("answer %q confirm %v yes %v: %v\n%s", tt.answer, tt.confirm, tt.yes, err, out.String())
		}
		if tt.confirm && tt.yes && (err == nil || !strings.Contains(err.Error(), "without --yes")) {
			t.Errorf("--yes refusal does not say to rerun without it: %v", err)
		}
	}
}

// sqliteItem is a SQLite candidate for a database file, its directory taken as the project.
func sqliteItem(t *testing.T, path string) candidate {
	t.Helper()
	project, relative, issue := resolveSQLite(filepath.Dir(path), path)
	if issue != "" {
		t.Fatal(issue)
	}
	return candidate{source: backup.Source{Type: "sqlite", Path: path}, project: project, relative: relative}
}

// sqliteCandidates discovers the SQLite candidates of the given projects with their indices.
func sqliteCandidates(t *testing.T, o Options, projects ...string) ([]candidate, []int) {
	t.Helper()
	candidates := o.discover(t.Context(), flags{laravel: directories(projects)}, nil)
	var indices []int
	for i, item := range candidates {
		if item.source.Type == "sqlite" {
			indices = append(indices, i)
		}
	}
	if len(indices) != len(projects) {
		t.Fatalf("SQLite candidates %d of %d", len(indices), len(projects))
	}
	return candidates, indices
}

func secretFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
		t.Errorf("mode of %s: %v %v, want %v", path, info, err, mode)
	}
}

func TestS5_SET_8_SQLiteSwappedForASymlinkAfterDiscoveryIsRefused(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "private", "key")
	secretFile(t, secret)
	project := laravelProject(t, "swap", "DB_CONNECTION=sqlite\nDB_DATABASE=x/private/key\n")
	secretFile(t, filepath.Join(project, "x", "private", "key"))
	var out bytes.Buffer
	o := Options{TestMode: true, Out: &out}
	candidates, indices := sqliteCandidates(t, o, project)
	// The project owner replaces a directory below the project while setup waits at its prompts.
	if err := os.RemoveAll(filepath.Join(project, "x")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "x")); err != nil {
		t.Fatal(err)
	}
	completed, _, status := o.configure(t.Context(), bufio.NewReader(strings.NewReader("")), candidates, indices, flags{yes: true}, "")
	if len(completed) != 0 || status == 0 || strings.Contains(out.String(), "usermod") {
		t.Fatalf("swapped SQLite path accepted: %+v status %d\n%s", completed, status, out.String())
	}
	assertMode(t, secret, 0o600)
	assertMode(t, filepath.Dir(secret), 0o700)
}

func TestS5_SET_8_SQLiteHardLinkIsRefused(t *testing.T) {
	outside := t.TempDir()
	database := laravelProject(t, "database", "DB_CONNECTION=sqlite\n")
	wal := laravelProject(t, "wal", "DB_CONNECTION=sqlite\n", "database.sqlite")
	links := map[string]string{
		filepath.Join(outside, "db"):  filepath.Join(database, "database", "database.sqlite"),
		filepath.Join(outside, "wal"): filepath.Join(wal, "database", "database.sqlite-wal"),
	}
	for secret, link := range links {
		secretFile(t, secret)
		if err := os.Link(secret, link); err != nil {
			t.Skip("hard links are unavailable:", err)
		}
	}
	var out bytes.Buffer
	o := Options{TestMode: true, Out: &out}
	candidates, indices := sqliteCandidates(t, o, database, wal)
	completed, _, status := o.configure(t.Context(), bufio.NewReader(strings.NewReader("")), candidates, indices, flags{yes: true}, "")
	if len(completed) != 0 || status == 0 || strings.Contains(out.String(), "usermod") {
		t.Fatalf("hard-linked SQLite files accepted: %+v status %d\n%s", completed, status, out.String())
	}
	for secret := range links {
		assertMode(t, secret, 0o600)
	}
}

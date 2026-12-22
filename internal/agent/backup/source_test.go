package backup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/proto"
)

const exampleSources = `sources:
  - name: shop            # unique per server, [a-z0-9_-]{1,40}
    type: postgres        # postgres | mysql | sqlite
    database: shop
    host: 127.0.0.1       # or socket: /var/run/postgresql
    port: 5432
    user: watchet_backup
    password_file: /etc/watchet-agent/secrets/host-pg.pw   # written by backup setup
  - name: blog
    type: mysql
    docker: blog-db       # run the dump tool inside this container via the Docker API
    database: blog
    user: watchet_backup
    password_file: /etc/watchet-agent/secrets/docker-blog-db.pw
  - name: app
    type: sqlite
    path: /srv/app/data/app.db
`

func TestS5_CONF_1_SourceYAML(t *testing.T) {
	sources, err := ParseSources(strings.NewReader(exampleSources), "")
	if err != nil || len(sources) != 3 || sources[0].Port != 5432 || sources[1].Docker != "blog-db" || sources[2].Path != "/srv/app/data/app.db" {
		t.Fatalf("example: %+v, %v", sources, err)
	}
	sources, err = ParseSources(strings.NewReader("sources:\n - name: app\n   type: sqlite\n   path: '/with ''quote'' #text' # comment\n"), "")
	if err != nil || len(sources) != 1 || sources[0].Path != "/with 'quote' #text" {
		t.Fatalf("quoted path: %+v %v", sources, err)
	}
	for _, invalid := range []string{"\t- name: x", "  - name: &n", "  - name: *n", "  - name: [x]", "  - name: {x: y}", "  - name: |", "  - name: >-", "  - name: \"a\\nb\"", "  - name: \xff", "other: x", "  - name: !str x", "  - name: x\n   type: sqlite"} {
		if _, err := ParseSources(strings.NewReader("sources:\n"+invalid+"\n"), ""); err == nil || !strings.Contains(err.Error(), "line ") {
			t.Errorf("syntax %q: %v", invalid, err)
		}
	}
}

func TestS5_CONF_2_SourceValidationIsIsolated(t *testing.T) {
	base := "  - name: good\n    type: postgres\n    database: shop\n    host: ::1\n    password_file: /etc/watchet-agent/secrets/pg.pw\n"
	for _, input := range []string{
		"    type: postgres\n    database: x\n    docker: db\n",
		"  - name: BAD\n    type: sqlite\n    path: /db\n",
		"  - name: bad\n    type: sqlite\n    path: relative\n",
		"  - name: bad\n    type: sqlite\n    path: /db\n    host: localhost\n",
		"  - name: bad\n    type: other\n",
		"  - name: bad\n    type: postgres\n    host: localhost\n    database: -bad\n    password_file: /etc/watchet-agent/secrets/pg.pw\n",
		"  - name: bad\n    type: postgres\n    host: example.com\n    database: db\n    password_file: /etc/watchet-agent/secrets/pg.pw\n",
		"  - name: bad\n    type: postgres\n    host: localhost\n    socket: /db\n    database: db\n    password_file: /etc/watchet-agent/secrets/pg.pw\n",
		"  - name: bad\n    type: postgres\n    socket: db\n    database: db\n    password_file: /etc/watchet-agent/secrets/pg.pw\n",
		"  - name: bad\n    type: mysql\n    docker: -db\n    database: db\n    password_file: /etc/watchet-agent/secrets/my.pw\n",
		"  - name: bad\n    type: mysql\n    host: localhost\n    port: 65536\n    database: db\n    password_file: /etc/watchet-agent/secrets/my.pw\n",
		"  - name: bad\n    type: mysql\n    docker: db\n    port: 3306\n    database: db\n",
		"  - name: bad\n    type: mysql\n    host: localhost\n    database: db\n    password_file: /etc/watchet-agent/secrets/../db.pw\n",
		"  - name: bad\n    type: mysql\n    docker: db\n    database: db\n",
		"  - name: bad\n    type: sqlite\n    path: /db\n    unknown: field\n",
	} {
		if strings.HasPrefix(input, "    ") {
			input = "  - " + input[4:]
		}
		sources, err := ParseSources(strings.NewReader("sources:\n"+base+input), "")
		if err != nil || len(sources) != 2 || sources[0].Error != "" || sources[0].Port != 5432 || sources[0].User != "watchet_backup" || sources[1].Error == "" {
			t.Errorf("validation of %q: %+v %v", input, sources, err)
		}
	}
	sources, err := ParseSources(strings.NewReader("sources:\n - name: trust\n   type: postgres\n   database: db\n   docker: postgres-16\n"), "")
	if err != nil || len(sources) != 1 || sources[0].Error != "" {
		t.Fatalf("Docker trust: %+v %v", sources, err)
	}
}

func TestS5_CONF_2_S5_SRC_1_DuplicateSourcesCannotRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "databases.yaml")
	const yaml = `sources:
  - name: duplicate
    type: sqlite
    path: /first.db
  - name: duplicate
    type: sqlite
    path: /second.db
  - name: good
    type: sqlite
    path: /good.db
  - name: BAD
    type: unknown
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	var probed []string
	sources := LocalSources{Path: path, ToolVersion: func(_ context.Context, s Source, _ string) (string, error) {
		probed = append(probed, s.Name)
		return "sqlite fixture", nil
	}}
	sender := &testSender{}
	if err := sources.start(t.Context(), sender); err != nil {
		t.Fatal(err)
	}
	duplicate, ok := sources.Lookup("duplicate")
	report := sender.reports[0].Sources
	if !ok || duplicate.Error != "name is already used" || len(report) != 2 || report[0].Name != "duplicate" ||
		report[0].Error != duplicate.Error || strings.Join(probed, ",") != "good" {
		t.Fatalf("duplicate source remained runnable: lookup %+v, report %+v, probed %v", duplicate, report, probed)
	}
}

func TestS5_CONF_2_S5_DMP_1_PostgresSocketUsesConfiguredPort(t *testing.T) {
	config := `sources:
  - name: cluster
    type: postgres
    socket: /var/run/postgresql
    port: 5544
    database: db
    password_file: /etc/watchet-agent/secrets/cluster.pw
`
	sources, err := ParseSources(strings.NewReader(config), "")
	if err != nil || len(sources) != 1 || sources[0].Error != "" || sources[0].Port != 5544 {
		t.Fatalf("nondefault socket: %+v (%v)", sources, err)
	}
	sources[0].PasswordFile = ""
	plan, err := PrepareDump(sources[0], "watchet-agent", t.TempDir())
	if err != nil || !strings.Contains(strings.Join(plan.Argv, " "), "-h /var/run/postgresql -p 5544") {
		t.Fatalf("dump argv: %v (%v)", plan.Argv, err)
	}
	defer plan.Cleanup()
}

// A file error at start has no good list to put the error on: the report carries the error in place of the list, so
// the hub keeps the sources it knows, and a hub that does not know the field drops the report as invalid.
func TestS5_CONF_6_FileErrorAtStart(t *testing.T) {
	const app = "  - name: app\n    type: sqlite\n    path: /app.db\n"
	for name, tc := range map[string]struct {
		text string
		mode os.FileMode
		want string
	}{
		"typo in the top key":   {"source:\n" + app, 0o600, "line 1"},
		"broken later source":   {"sources:\n" + app + "  - name shop\n", 0o600, "line 5"},
		"unreadable by mode":    {"sources:\n" + app, 0, "permission denied"},
		"cut before the header": {"", 0o600, "line 1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.mode == 0 && os.Geteuid() == 0 {
				t.Skip("root reads every file")
			}
			path := filepath.Join(t.TempDir(), "databases.yaml")
			if err := os.WriteFile(path, []byte(tc.text), tc.mode); err != nil {
				t.Fatal(err)
			}
			sender := &testSender{}
			sources := LocalSources{Path: path, ToolVersion: func(context.Context, Source, string) (string, error) { return "3.40", nil }}
			if err := sources.start(t.Context(), sender); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sender.raw, `"sources":null`) || !strings.Contains(sender.reports[0].SourcesError, tc.want) {
				t.Fatalf("report = %s", sender.raw)
			}
			// The hub still runs the jobs it knows: each run fails with the file error.
			if source, ok := sources.Lookup("shop"); !ok || !strings.Contains(source.Error, tc.want) {
				t.Fatalf("lookup = %+v, %t", source, ok)
			}
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("sources:\n"+app), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := sources.Reload(t.Context()); err != nil {
				t.Fatal(err)
			}
			last := sender.reports[1]
			if last.SourcesError != "" || len(last.Sources) != 1 || last.Sources[0].Name != "app" || last.Sources[0].Error != "" {
				t.Fatalf("report of the fixed file = %s", sender.raw)
			}
			if _, ok := sources.Lookup("shop"); ok {
				t.Fatal("an unknown source is found after the file was fixed")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := sources.Reload(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sender.raw, `"sources":[]`) || strings.Contains(sender.raw, "sources_error") {
				t.Fatalf("report without a file = %s", sender.raw)
			}
		})
	}
}

type testSender struct {
	module.Sender
	raw     string // the last report
	reports []AgentStatus
}

func (s *testSender) Durable(name string, data any) error {
	report, ok := data.(proto.Report)
	if name != "report" || !ok || report.Name != "backup.agent_status" {
		return errors.New("unexpected report")
	}
	s.raw = string(report.Data)
	var status AgentStatus
	if err := json.Unmarshal(report.Data, &status); err != nil {
		return err
	}
	s.reports = append(s.reports, status)
	return nil
}

func TestS5_CONF_3_S5_CONF_4_S5_CONF_5_ReloadReportsStatus(t *testing.T) {
	dir := t.TempDir()
	path, confirmation := filepath.Join(dir, "databases.yaml"), filepath.Join(dir, "restic.confirmed")
	if err := os.WriteFile(path, []byte(exampleSources), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(confirmation, []byte("1970-01-01T00:20:34Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var probes []string
	initialized := true
	sources := LocalSources{
		Path: path, Confirmation: confirmation,
		ToolVersion: func(_ context.Context, source Source, tool string) (string, error) {
			probes = append(probes, source.Docker+"/"+tool)
			if tool == "mariadb-dump" {
				return "", os.ErrNotExist
			}
			return tool + " 2.5\nsecond line", nil
		},
		RepositoryStatus: func(context.Context) (string, bool) { return "restic 0.20.0", initialized },
	}
	sender, registry := &testSender{}, &module.Registry{}
	if err := registry.Register(sources.Module()); err != nil {
		t.Fatal(err)
	}
	if err := registry.Start(t.Context(), sender); err != nil {
		t.Fatal(err)
	}
	if len(sender.reports) != 1 || len(sender.reports[0].Sources) != 3 || !sender.reports[0].Repo.Initialized ||
		sender.reports[0].Repo.PasswordConfirmedAt == nil || *sender.reports[0].Repo.PasswordConfirmedAt != 1234 ||
		sender.reports[0].Sources[1].ToolVersion != "mysqldump 2.5" || strings.Join(probes, ",") != "/pg_dump,blog-db/mariadb-dump,blog-db/mysqldump,/sqlite3" {
		t.Fatalf("startup reports %+v, probes %v", sender.reports, probes)
	}
	initialized = false
	if err := os.WriteFile(path, []byte("sources:\n  - name: changed\n    type: sqlite\n    path: /db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry.Reload(t.Context())
	if len(sender.reports) != 2 || len(sender.reports[1].Sources) != 1 || sender.reports[1].Sources[0].Name != "changed" || sender.reports[1].Repo.Initialized {
		t.Fatalf("reload reports %+v", sender.reports)
	}
	if err := os.WriteFile(path, []byte("sources:\n\tbad\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry.Reload(t.Context())
	if len(sender.reports) != 3 || !strings.Contains(sender.reports[2].Sources[0].Error, "line 2") {
		t.Fatalf("invalid reload reports %+v", sender.reports)
	}
	if source, ok := sources.Lookup("changed"); !ok || source.Error == "" {
		t.Fatalf("source remains runnable after invalid reload: %+v", source)
	}
}

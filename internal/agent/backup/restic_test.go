package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	testServer     = "01J00000000000000000000000"
	testSnapshot   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testRepository = "https://localhost/api/watchet/restic/" + testServer + "/"
	runArgs        = `{"run_id":"01J00000000000000000000001","job_id":"01J00000000000000000000002","source":"shop","slot_ms":0}`
)

func writeExecutable(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func resticFixture(t *testing.T, version, script string) (*Engine, Options) {
	t.Helper()
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	secrets := filepath.Join(etc, "secrets")
	cache := filepath.Join(dir, "cache")
	for _, path := range []string{secrets, cache} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(secrets, "restic.pw"): "repository-fixture-value\n",
		filepath.Join(secrets, "pg.pw"):     "database-fixture-value\n",
		filepath.Join(etc, "databases.yaml"): "sources:\n  - name: shop\n    type: postgres\n    host: localhost\n" +
			"    database: shop\n    password_file: " + filepath.Join(secrets, "pg.pw") + "\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeExecutable(t, filepath.Join(dir, "pg_dump"), "printf 'pg_dump fixture 1.0\\n'\n")
	writeExecutable(t, filepath.Join(dir, "restic"), `
if [ "$1" = version ]; then printf 'restic `+version+` compiled for linux/arm64\n'; exit 0; fi
shift 3
if [ "$1" = cat ]; then exit 0; fi
`+script)
	options := Options{
		Restic: filepath.Join(dir, "restic"), Etc: etc, Cache: cache, Self: filepath.Join(dir, "watchet-agent"),
		Search: dir, HubSocket: "wss://localhost/api/watchet/agent/ws", AgentToken: "agent-fixture-value",
		ServerID: func() string { return testServer }, Clock: clock.NewFake(time.Unix(1_700_000_000, 0)),
	}
	return New(options), options
}

func configureEngine(t *testing.T, engine *Engine) *module.Registry {
	t.Helper()
	return configureEngineForURL(t, engine, testRepository)
}

func configureEngineForURL(t *testing.T, engine *Engine, url string) *module.Registry {
	t.Helper()
	registry := &module.Registry{}
	if err := engine.Register(registry, &cmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Start(t.Context(), &testSender{}); err != nil {
		t.Fatal(err)
	}
	applyRepository(registry, url)
	return registry
}

func applyRepository(registry *module.Registry, repository string) {
	raw, _ := json.Marshal(map[string]any{"backup": map[string]string{"repo_url": repository}})
	registry.Apply(raw)
}

func waitFixture(t *testing.T, path string) string {
	t.Helper()
	for range 200 {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			return string(data)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("fixture did not write %s", filepath.Base(path))
	return ""
}

func TestS5_AGT_1_S5_AGT_2_S5_AGT_3_S5_AGT_8_S5_DMP_4_BackupCommand(t *testing.T) {
	t.Setenv("FORBIDDEN_PARENT_VAR", "not passed")
	engine, options := resticFixture(t, "0.20.0", `
printf '%s\n' "$@" > "$HOME/argv"
[ -z "$FORBIDDEN_PARENT_VAR" ] && [ -z "$WATCHET_AGENT_TOKEN" ] || exit 91
printf '%s\n' "$RESTIC_REPOSITORY" "$RESTIC_REST_USERNAME" "$RESTIC_REST_PASSWORD" "$RESTIC_PASSWORD_FILE" "$RESTIC_CACHE_DIR" "$TMPDIR" "$GOGC" "$PGPASSFILE" > "$HOME/environment"
printf '{"message_type":"status","bytes_done":27}\n'
printf '%70000s\n' long
printf '{"message_type":"summary","snapshot_id":"`+testSnapshot+`","total_bytes_processed":27,"data_added":12}\n'
`)
	registry := configureEngine(t, engine)
	applyRepository(registry, "https://other.example/api/watchet/restic/"+testServer+"/")
	applyRepository(registry, "https://localhost/api/watchet/restic/other/")
	var progress []any
	result := engine.run(t.Context(), json.RawMessage(runArgs), func(value any) { progress = append(progress, value) })
	if !result.OK || result.Snapshot == nil || result.Snapshot.ID != testSnapshot || result.Snapshot.ShortID != testSnapshot[:8] ||
		result.Snapshot.File != "shop.dump" || result.DumpBytes != 27 || result.AddedBytes != 12 || len(progress) != 1 {
		t.Fatalf("result: %+v, progress: %+v", result, progress)
	}
	args := waitFixture(t, filepath.Join(options.Cache, "argv"))
	for _, want := range []string{
		"backup\n--stdin-from-command\n--stdin-filename\nshop.dump", "--host\n" + testServer,
		"--tag\nwatchet-src:shop", "--tag\nwatchet-run:01J00000000000000000000001", "dump-check\n--type\npostgres\n--\npg_dump",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("missing command sequence %q", want)
		}
	}
	if strings.Contains(args, "fixture-value") {
		t.Fatal("argv contains a secret")
	}
	environment := strings.Split(strings.TrimSpace(waitFixture(t, filepath.Join(options.Cache, "environment"))), "\n")
	if len(environment) != 8 || environment[0] != "rest:"+testRepository || environment[1] != testServer ||
		environment[2] != options.AgentToken || environment[3] != filepath.Join(options.Etc, "secrets/restic.pw") ||
		environment[4] != filepath.Join(options.Cache, "restic") || environment[5] != filepath.Join(options.Cache, "tmp") || environment[6] != "50" {
		t.Fatal("restic environment differs from the contract")
	}
	if _, err := os.Stat(environment[7]); !os.IsNotExist(err) {
		t.Fatalf("temporary credentials remain: %v", err)
	}
}

// A hub whose certificate chains only to the agent's CA file must be reachable by restic too.
func TestS5_AGT_2_ResticTrustsTheAgentCAFile(t *testing.T) {
	_, options := resticFixture(t, "0.20.0", `
printf '%s\n' "${RESTIC_CACERT-unset}" > "$HOME/cacert"
printf '{"message_type":"summary","snapshot_id":"`+testSnapshot+`","total_bytes_processed":1,"data_added":1}\n'
`)
	options.CAFile = "/etc/watchet-agent/ca.pem"
	engine := New(options)
	configureEngine(t, engine)
	if result := engine.run(t.Context(), json.RawMessage(runArgs), func(any) {}); !result.OK {
		t.Fatalf("result: %+v", result)
	}
	if got := strings.TrimSpace(waitFixture(t, filepath.Join(options.Cache, "cacert"))); got != options.CAFile {
		t.Fatalf("backup RESTIC_CACERT: %q", got)
	}
	setup := SetupRepositoryCommand(options, testServer, testRepository, "cat", "config")
	if !slices.Contains(setup.Env, "RESTIC_CACERT="+options.CAFile) {
		t.Fatal("setup restic command does not trust the CA file")
	}
	homes := slices.DeleteFunc(slices.Clone(setup.Env), func(s string) bool { return !strings.HasPrefix(s, "HOME=") })
	if !slices.Contains(setup.Argv, "--no-cache") || !slices.Equal(homes, []string{"HOME=" + NoHome}) {
		t.Fatalf("setup runs restic as root with the service's cache or home: %q %q", setup.Argv, setup.Env)
	}
	options.CAFile = ""
	setup = SetupRepositoryCommand(options, testServer, testRepository, "cat", "config")
	if slices.ContainsFunc(setup.Env, func(s string) bool { return strings.HasPrefix(s, "RESTIC_CACERT=") }) {
		t.Fatal("RESTIC_CACERT set without a CA file")
	}
}

func TestS5_AGT_3_RerunReturnsLandedSnapshot(t *testing.T) {
	engine, options := resticFixture(t, "0.20.0", `
printf '%s\n' "$@" > "$HOME/argv"
[ "$1" = snapshots ] || exit 80
printf '[{"id":"`+testSnapshot+`","time":"2026-12-07T00:00:00Z","paths":["/shop.dump"],"summary":{"total_bytes_processed":413,"data_added":19}}]\n'
`)
	configureEngine(t, engine)
	ctx := cmd.WithRecovery(t.Context())
	result := engine.run(ctx, json.RawMessage(runArgs), func(any) {})
	if !result.OK || result.Snapshot == nil || result.Snapshot.ID != testSnapshot || result.DumpBytes != 413 || result.AddedBytes != 19 ||
		!strings.Contains(waitFixture(t, filepath.Join(options.Cache, "argv")), "watchet-run:01J00000000000000000000001") {
		t.Fatalf("rerun result %+v", result)
	}
}

func TestS5_AGT_4_ModuleDeadlineStopsProcessGroup(t *testing.T) {
	engine, options := resticFixture(t, "0.20.0", `
trap 'printf caught > "$HOME/signal"; printf diagnostic >&2' INT
printf ready > "$HOME/executing"
while :; do :; done
`)
	configureEngine(t, engine)
	fake := options.Clock.(*clock.Fake)
	ctx, cancel := clock.WithTimeout(t.Context(), fake, 4*time.Minute)
	defer cancel()
	result := make(chan RunResult, 1)
	progress := make(chan any, 4)
	go func() { result <- engine.run(ctx, json.RawMessage(runArgs), func(p any) { progress <- p }) }()
	waitFixture(t, filepath.Join(options.Cache, "executing"))
	select {
	case <-progress:
	case <-time.After(time.Second):
		t.Fatal("did not report initial progress")
	}
	fake.Advance(time.Minute)
	select {
	case <-progress:
	case <-time.After(time.Second):
		t.Fatal("did not report periodic progress")
	}
	fake.Advance(2*time.Minute + 25*time.Second)
	waitFixture(t, filepath.Join(options.Cache, "signal"))
	fake.Advance(30 * time.Second)
	select {
	case got := <-result:
		if got.OK || got.Error != "timeout" || !strings.Contains(got.LogTail, "diagnostic") || ctx.Err() != nil {
			t.Fatalf("timeout result %+v, framework %v", got, ctx.Err())
		}
	case <-time.After(time.Second):
		t.Fatal("module did not return before the framework deadline")
	}
}

func TestS5_AGT_5_ErrorMappingAndSecretTail(t *testing.T) {
	for _, tt := range []struct{ script, want string }{
		{"exit 12", "wrong repository password"},
		{"exit 10", "repository not initialized"},
		{`printf 'request failed: HTTP 507\n' >&2; exit 1`, "storage refused by hub"},
		{`printf 'framing check failed: missing head\n' >&2; exit 1`, "framing check failed: missing head"},
		{`printf 'dump tool exited with code 17\n' >&2; exit 1`, "dump tool exited with code 17"},
		{`printf '%s' 'repository-fixture-value'; printf '%s' 'agent-fixture-value' >&2; printf '%s' 'repo' >&2;
printf '%s' 'sitory-fixture-value database-fixture-value' >&2; printf '%4073s' end >&2; exit 19`, "restic exited with code 19"},
	} {
		engine, _ := resticFixture(t, "0.20.0", tt.script)
		configureEngine(t, engine)
		got := engine.run(t.Context(), json.RawMessage(runArgs), func(any) {})
		if got.OK || got.Error != tt.want || got.Snapshot != nil || len(got.LogTail) > 4096 || strings.Contains(got.LogTail, "fixture-value") {
			t.Errorf("mapping wanted %q, got %q with %d log bytes", tt.want, got.Error, len(got.LogTail))
		}
	}
}

func TestS5_AGT_6_MaintenanceRefusedDeleteSkipsPrune(t *testing.T) {
	engine, options := resticFixture(t, "0.20.0", `
printf '%s\n' "$*" >> "$HOME/steps"
case "$1" in
  unlock) exit 1 ;;
  forget) printf '[{"remove":[{"id":"`+testSnapshot+`"}]}]\n' ;;
  snapshots) printf '[{"id":"`+testSnapshot+`"}]\n' ;;
  check) exit 0 ;;
  *) exit 9 ;;
esac
`)
	configureEngine(t, engine)
	args := json.RawMessage(`{"policies":[{"source":"shop","keep":{"last":3,"daily":7,"weekly":0,"monthly":1}}],"keep_within_days":15,"check_subset_pct":5}`)
	got := engine.maintain(t.Context(), args, func(any) {})
	steps := strings.Split(strings.TrimSpace(waitFixture(t, filepath.Join(options.Cache, "steps"))), "\n")
	if got.OK || got.CheckOK == nil || !*got.CheckOK || !strings.Contains(got.Error, "deletes refused by hub") || len(steps) != 4 ||
		steps[0] != "unlock" || !strings.Contains(steps[1], "--group-by host --keep-last 3 --keep-daily 7 --keep-monthly 1 --keep-within 15d") ||
		!strings.HasPrefix(steps[2], "snapshots ") || steps[3] != "check --read-data-subset=5%" {
		t.Fatalf("maintenance result %+v; steps %q", got, steps)
	}
}

func TestS5_AGT_6_S5_AGT_8_MaintenanceStreamsLargeArrays(t *testing.T) {
	removed := `{"id":"` + testSnapshot + `"}`
	kept := `{"id":"` + strings.Repeat("a", 64) + `"}`
	large := strings.Repeat(kept+",", 1000) + kept
	for _, command := range []string{"forget", "snapshots"} {
		t.Run(command, func(t *testing.T) {
			forget, snapshots := `[{"remove":[`+removed+`]}]`, `[`+kept+`]`
			if command == "forget" {
				forget = `[{"keep":[` + large + `],"remove":[` + removed + `]}]`
			} else {
				snapshots = `[` + large + `]`
			}
			engine, _ := resticFixture(t, "0.20.0", `
case "$1" in
  forget) printf '%s\n' '`+forget+`' ;;
  snapshots) printf '%s\n' '`+snapshots+`' ;;
  prune) printf '{"size_removed":42}\n' ;;
esac
`)
			configureEngine(t, engine)
			args := json.RawMessage(`{"policies":[{"source":"shop","keep":{"last":3}}],"keep_within_days":15,"check_subset_pct":5}`)
			got := engine.maintain(t.Context(), args, func(any) {})
			if !got.OK || got.Forgotten != 1 || got.PrunedBytes != 42 {
				t.Fatalf("maintenance rejected the large %s array: %+v", command, got)
			}
		})
	}
}

func TestS5_AGT_7_S5_CONF_3_WaitsForReadinessAndRejectsOldVersion(t *testing.T) {
	engine, options := resticFixture(t, "0.17.0", "exit 1")
	registry := &module.Registry{}
	if err := engine.Register(registry, &cmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Start(t.Context(), &testSender{}); err != nil {
		t.Fatal(err)
	}
	result := make(chan RunResult, 1)
	go func() { result <- engine.run(t.Context(), json.RawMessage(runArgs), func(any) {}) }()
	select {
	case got := <-result:
		t.Fatalf("returned before applying repository config: %+v", got)
	case <-time.After(30 * time.Millisecond):
	}
	options.Clock.(*clock.Fake).Advance(time.Minute)
	select {
	case got := <-result:
		if got.OK || got.Error != "backup module not ready" {
			t.Fatalf("readiness timeout %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("readiness timer did not fire")
	}
	applyRepository(registry, testRepository)
	got := engine.run(t.Context(), json.RawMessage(runArgs), func(any) {})
	if got.OK || got.Error != "restic 0.17.1 or newer required" {
		t.Fatalf("old-version result %+v", got)
	}
}

// restic that did not answer once, such as on a busy machine at boot, must not stop the backups for good.
func TestS5_AGT_7_FailedVersionCheckIsRepeated(t *testing.T) {
	engine, options := resticFixture(t, "0.18.0", "exit 1")
	good, err := os.ReadFile(options.Restic)
	if err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, options.Restic, "exit 9\n")
	registry := &module.Registry{}
	if err := engine.Register(registry, &cmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Start(t.Context(), &testSender{}); err != nil {
		t.Fatal(err)
	}
	applyRepository(registry, testRepository)
	if issue := engine.waitReady(t.Context()); issue != "cannot run restic: exit code 9" {
		t.Fatalf("issue %q", issue)
	}
	if err := os.WriteFile(options.Restic, good, 0o700); err != nil {
		t.Fatal(err)
	}
	if issue := engine.waitReady(t.Context()); issue != "" {
		t.Fatalf("issue after restic answers: %q", issue)
	}
	if source, ok := engine.local.Lookup("shop"); !ok || strings.Contains(source.Error, "restic") {
		t.Fatalf("the source keeps the old issue: %+v", source)
	}
}

func TestS5_AGT_7_UnusableCacheKeepsAgentRunning(t *testing.T) {
	_, options := resticFixture(t, "0.17.1", "exit 1")
	options.Cache = filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(options.Cache, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	engine := New(options)
	registry := &module.Registry{}
	if err := engine.Register(registry, &cmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	sender := &testSender{}
	if err := registry.Start(t.Context(), sender); err != nil {
		t.Fatalf("an unusable cache stopped the agent: %v", err)
	}
	applyRepository(registry, testRepository)
	got := engine.run(t.Context(), json.RawMessage(runArgs), func(any) {})
	want := "cannot use " + options.Cache
	if got.OK || !strings.HasPrefix(got.Error, want) || !strings.Contains(got.Error, "run the install command again") {
		t.Fatalf("run with an unusable cache %+v", got)
	}
	if len(sender.reports) != 1 || len(sender.reports[0].Sources) != 1 || !strings.HasPrefix(sender.reports[0].Sources[0].Error, want) {
		t.Fatalf("source status %+v", sender.reports)
	}
}

// lockedSender is a testSender the engine's start goroutine and the test may use at once.
type lockedSender struct {
	mu sync.Mutex
	testSender
}

func (s *lockedSender) Durable(name string, data any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.testSender.Durable(name, data)
}

func (s *lockedSender) reported(source string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, report := range s.reports {
		if slices.ContainsFunc(report.Sources, func(s SourceStatus) bool { return s.Name == source }) {
			return true
		}
	}
	return false
}

func TestS5_CONF_3_ReloadDuringStartupIsApplied(t *testing.T) {
	engine, options := resticFixture(t, "0.18.0", "exit 1")
	dir := filepath.Dir(options.Restic)
	started, gate := filepath.Join(dir, "cat.started"), filepath.Join(dir, "cat.gate")
	// The first status read parses databases.yaml, then waits in "restic cat config" until the test opens the gate.
	writeExecutable(t, options.Restic, `
if [ "$1" = version ]; then printf 'restic 0.18.0 compiled for linux/arm64\n'; exit 0; fi
shift 3
if [ "$1" = cat ]; then
  printf started > `+started+`
  while [ ! -e `+gate+` ]; do sleep 0.01; done
  exit 0
fi
exit 1
`)
	registry := &module.Registry{}
	if err := engine.Register(registry, &cmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	sender := &lockedSender{}
	if err := registry.Start(t.Context(), sender); err != nil {
		t.Fatal(err)
	}
	applyRepository(registry, testRepository)
	waitFixture(t, started)
	sources := filepath.Join(options.Etc, "databases.yaml")
	edited := "sources:\n  - name: billing\n    type: postgres\n    host: localhost\n    database: billing\n" +
		"    password_file: " + filepath.Join(options.Etc, "secrets", "pg.pw") + "\n"
	if err := os.WriteFile(sources, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	registry.Reload(t.Context())
	if err := os.WriteFile(gate, []byte("open"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A command waiting for the engine must already see the edited sources.
	engine.waitReady(t.Context())
	if _, ok := engine.local.Lookup("billing"); !ok {
		t.Fatal("the engine was ready before the reload sent during startup was applied")
	}
	if !sender.reported("billing") {
		t.Fatal("the reload sent during startup was not reported")
	}
}

// The database container is often still starting when the agent starts after a reboot.
func TestS5_CONF_4_S5_AGT_3_RunRepeatsAFailedToolCheck(t *testing.T) {
	engine, options := resticFixture(t, "0.20.0", `
printf '{"message_type":"summary","snapshot_id":"`+testSnapshot+`","total_bytes_processed":27,"data_added":12}\n'
`)
	tool := filepath.Join(options.Search, "pg_dump")
	writeExecutable(t, tool, "exit 1\n")
	registry, sender := &module.Registry{}, &lockedSender{}
	if err := engine.Register(registry, &cmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Start(t.Context(), sender); err != nil {
		t.Fatal(err)
	}
	applyRepository(registry, testRepository)
	run := func() RunResult { return engine.run(t.Context(), json.RawMessage(runArgs), func(any) {}) }
	if result := run(); result.OK || result.Error != "pg_dump version check failed" {
		t.Fatalf("run without the tool: %+v", result)
	}
	reports := len(sender.reports)
	writeExecutable(t, tool, "printf 'pg_dump fixture 1.0\\n'\n")
	if result := run(); !result.OK {
		t.Fatalf("run after the tool came back: %+v", result)
	}
	if len(sender.reports) != reports+1 {
		t.Fatalf("the hub got %d new reports", len(sender.reports)-reports)
	}
	if source := sender.reports[reports].Sources[0]; source.Error != "" || source.ToolVersion != "pg_dump fixture 1.0" {
		t.Fatalf("reported source: %+v", source)
	}
	if result := run(); !result.OK || len(sender.reports) != reports+1 {
		t.Fatalf("next run: %+v, reports %d", result, len(sender.reports)-reports)
	}
}

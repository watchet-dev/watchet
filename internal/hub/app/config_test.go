package app

import (
	"bytes"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestS0_CFG_1_Precedence(t *testing.T) {
	tests := []struct {
		env, flag, field, envValue, flagValue string
	}{
		{"WATCHET_HTTP", "--http", "HTTP", "127.0.0.1:8091", "localhost:8092"},
		{"WATCHET_DATA_DIR", "--dir", "DataDir", "data", "other"},
		{"WATCHET_PUBLIC_URL", "--public-url", "PublicURL", "https://one.test", "https://two.test"},
		{"WATCHET_MACHINE_URL", "--machine-url", "MachineURL", "https://one.test", "https://two.test"},
		{"WATCHET_ENCRYPTION_KEY", "", "EncryptionKey", strings.Repeat("1", 64), ""},
		{"WATCHET_ENCRYPTION_KEYS_OLD", "", "EncryptionKeysOld", strings.Repeat("2", 64), ""},
		{"WATCHET_LOG_LEVEL", "--log-level", "LogLevel", "warn", "debug"},
		{"WATCHET_LOG_FORMAT", "--log-format", "LogFormat", "json", "text"},
		{"WATCHET_TRUSTED_PROXIES", "", "TrustedProxies", "none", ""},
		{"WATCHET_DEV", "--dev", "Dev", "true", "false"},
		{"WATCHET_METRICS_TOKEN", "", "MetricsToken", strings.Repeat("m", 32), ""},
		{"WATCHET_HEARTBEAT_URL", "", "HeartbeatURL", "https://beat.test/fixture", ""},
		{"WATCHET_MIN_FREE_MB", "", "MinFreeMB", "128", ""},
		{"WATCHET_TELEGRAM_API_URL", "", "TelegramAPIURL", "http://127.0.0.1:9", ""},
		{"GOMEMLIMIT", "", "GOMEMLIMIT", "off", ""},
		{"GOGC", "", "GOGC", "off", ""},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			defaults, err := LoadConfig(nil, envLookup(nil))
			if err != nil || defaults.Source[tt.env] != "default" {
				t.Fatalf("default source: %v, %v", defaults.Source, err)
			}
			env := envLookup(map[string]string{tt.env: tt.envValue})
			fromEnv, err := LoadConfig(nil, env)
			if err != nil || fromEnv.Source[tt.env] != "env" {
				t.Fatalf("env source: %v, %v", fromEnv.Source, err)
			}
			value := reflect.ValueOf(fromEnv).FieldByName(tt.field)
			if !value.IsValid() || reflect.DeepEqual(value.Interface(), reflect.ValueOf(defaults).FieldByName(tt.field).Interface()) {
				t.Fatal("environment did not change the config field")
			}
			if tt.flag == "" {
				return
			}
			fromFlag, err := LoadConfig([]string{tt.flag + "=" + tt.flagValue}, env)
			if err != nil || fromFlag.Source[tt.env] != "flag" || reflect.DeepEqual(reflect.ValueOf(fromFlag).FieldByName(tt.field).Interface(), value.Interface()) {
				t.Fatalf("flag override: %v, %v", fromFlag.Source, err)
			}
		})
	}
	cfg, err := LoadConfig(nil, envLookup(nil))
	if err != nil || cfg.HTTP != "127.0.0.1:8090" || cfg.DataDir != "./wt_data" || cfg.LogLevel != "info" ||
		cfg.LogFormat != "text" || cfg.MinFreeMB != 512 || len(cfg.TrustedProxies) != 2 {
		t.Fatal("default config differs from the config table")
	}
}

func envLookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func TestS0_CFG_2_InvalidConfigDoesNotEchoValues(t *testing.T) {
	for _, name := range []string{
		"WATCHET_HTTP", "WATCHET_PUBLIC_URL", "WATCHET_MACHINE_URL", "WATCHET_ENCRYPTION_KEY",
		"WATCHET_ENCRYPTION_KEYS_OLD", "WATCHET_LOG_LEVEL", "WATCHET_LOG_FORMAT", "WATCHET_TRUSTED_PROXIES",
		"WATCHET_DEV", "WATCHET_METRICS_TOKEN", "WATCHET_HEARTBEAT_URL", "WATCHET_MIN_FREE_MB", "WATCHET_TELEGRAM_API_URL",
	} {
		const input = "test-canary: value"
		_, err := LoadConfig(nil, envLookup(map[string]string{name: input}))
		if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), input) {
			t.Errorf("%s validation: %v", name, err)
		}
	}
	var output bytes.Buffer
	if code := Run(t.Context(), nil, envLookup(map[string]string{"WATCHET_ENCRYPTION_KEY": "canary-invalid-value"}), nil, &output); code != 2 || strings.Contains(output.String(), "canary-invalid-value") || strings.Count(output.String(), "\n") != 1 {
		t.Fatalf("invalid serve exit = %d", code)
	}
	_, err := LoadConfig([]string{"--http=bad"}, envLookup(nil))
	if err == nil || !strings.Contains(err.Error(), "--http") {
		t.Fatalf("flag validation: %v", err)
	}
	if _, err := LoadConfig([]string{"--http=localhost:8090"}, envLookup(map[string]string{"WATCHET_HTTP": "invalid"})); err != nil {
		t.Fatalf("flag should override invalid lower priority value: %v", err)
	}
}

func TestS0_CFG_3_Origin(t *testing.T) {
	for input, want := range map[string]string{
		"https://Hub.Example.com:443/": "https://hub.example.com",
		"http://localhost:80/":         "http://localhost",
		"http://127.10.20.30:8090":     "http://127.10.20.30:8090",
		"http://[::1]/":                "http://[::1]",
		"http://public.test":           "",
		"http://100.101.102.103:9090":  "http://100.101.102.103:9090",
		"http://192.168.1.5:9090":      "http://192.168.1.5:9090",
		"http://10.0.0.2":              "http://10.0.0.2",
		"http://[fd7a:115c:a1e0::1]":   "http://[fd7a:115c:a1e0::1]",
		"http://Pi.Tail1234.ts.net:90": "http://pi.tail1234.ts.net:90",
		"http://.ts.net":               "",
		"http://ts.net":                "",
		"http://100.128.0.1":           "",
		"http://8.8.8.8":               "",
		"https://user@hub.test":        "",
		"https://hub.test?":            "",
		"https://hub.test#":            "",
		"https://hub.test/path":        "",
		"ftp://hub.test":               "",
		"//hub.test":                   "",
		"https://hub.test:0":           "",
		"https://":                     "",
	} {
		got, err := NormalizeOrigin(input, false)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("origin %q: %q, %v", input, got, err)
		}
	}
	if got, err := NormalizeOrigin("http://hub.test", true); err != nil || got != "http://hub.test" {
		t.Fatalf("dev origin: %q, %v", got, err)
	}
	cfg, err := LoadConfig(nil, envLookup(map[string]string{"WATCHET_PUBLIC_URL": "https://env.test"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplySettings("https://stored.test", "https://machine.test"); err != nil ||
		cfg.PublicURL != "https://env.test" || cfg.MachineURL != "https://machine.test" || cfg.Source["WATCHET_MACHINE_URL"] != "settings" {
		t.Fatalf("settings fallback: %v", err)
	}
}

func TestS0_CFG_4_MemoryDefaults(t *testing.T) {
	for _, supplied := range []bool{false, true} {
		env := map[string]string{}
		if supplied {
			env["GOMEMLIMIT"], env["GOGC"] = "off", "off"
		}
		cfg, err := LoadConfig(nil, envLookup(env))
		if err != nil {
			t.Fatal(err)
		}
		var memory int64
		var gc int
		cfg.applyMemory(func(n int64) { memory = n }, func(n int) { gc = n })
		if supplied && (memory != 0 || gc != 0) || !supplied && (memory != 80<<20 || gc != 50) {
			t.Fatalf("memory=%d, gc=%d for supplied=%v", memory, gc, supplied)
		}
	}
}

func TestS0_CFG_5_S0_LOG_1_S0_LOG_4_ConfigLogging(t *testing.T) {
	token := strings.Repeat("m", 32)
	key := strings.Repeat("a", 64)
	cfg, err := LoadConfig(nil, envLookup(map[string]string{
		"WATCHET_METRICS_TOKEN": token, "WATCHET_ENCRYPTION_KEY": key,
		"WATCHET_HEARTBEAT_URL": "https://beat.test/private-path", "WATCHET_LOG_FORMAT": "json",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	log := newLogger(cfg, &out)
	cfg.logEffective(log, []string{"WATCHET_DATA_DIR=data", "WATCHET_UNKNOWN=hidden", "WATCHET_ZZZ=private", "PATH=/bin"})
	log.Info("test", "details", token, "encryption_key", key)
	got := out.String()
	for _, value := range []string{token, key, "private-path", "hidden", "private", "PATH=/bin"} {
		if strings.Contains(got, value) {
			t.Fatal("configuration or logging disclosed a value")
		}
	}
	if strings.Count(got, "effective config") != 1 || strings.Count(got, "unknown WATCHET variables") != 1 ||
		!strings.Contains(got, "beat.test") || !strings.Contains(got, "WATCHET_UNKNOWN") ||
		!strings.Contains(got, `"details":"***"`) || !strings.Contains(got, `"encryption_key":"***"`) {
		t.Fatalf("unexpected log shape: %q", got)
	}
}

func FuzzOrigin(f *testing.F) {
	f.Add("https://Hub.test:443/", false)
	f.Add("http://[::1]", false)
	f.Add("http://hub.test", true)
	f.Fuzz(func(t *testing.T, input string, dev bool) {
		normalized, err := NormalizeOrigin(input, dev)
		if err == nil {
			again, err := NormalizeOrigin(normalized, dev)
			if err != nil || again != normalized {
				t.Fatal("normalization was not idempotent")
			}
		}
	})
}

func TestS2_SCH_1_ChecksConcurrency(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value string
		want  int
	}{
		{"", 8}, {"1", 1}, {"64", 64}, {"0", 0}, {"65", 0}, {"two", 0},
	} {
		cfg, err := LoadConfig(nil, func(name string) (string, bool) {
			return tc.value, name == "WATCHET_CHECKS_CONCURRENCY" && tc.value != ""
		})
		if cfg.ChecksConcurrency != tc.want || (err != nil) != (tc.want == 0) {
			t.Errorf("concurrency %q: got %d (%v)", tc.value, cfg.ChecksConcurrency, err)
		}
	}
}

func TestS14_CFG_1_BackupBucket(t *testing.T) {
	valid := map[string]string{
		"WATCHET_BACKUP_S3_ENDPOINT": "https://s3.example.com", "WATCHET_BACKUP_S3_BUCKET": "dumps",
		"WATCHET_BACKUP_S3_PREFIX": "hub/backups", "WATCHET_BACKUP_S3_ACCESS_KEY_ID": "AKIDEXAMPLE",
		"WATCHET_BACKUP_S3_SECRET_ACCESS_KEY": "test-canary-secret",
	}
	with := func(changes map[string]string) map[string]string {
		out := maps.Clone(valid)
		for key, value := range changes {
			if value == "" {
				delete(out, key)
			} else {
				out[key] = value
			}
		}
		return out
	}
	cfg, err := LoadConfig(nil, envLookup(nil))
	if err != nil || cfg.BackupS3 != nil {
		t.Fatalf("no bucket = %+v, %v", cfg.BackupS3, err)
	}
	cfg, err = LoadConfig(nil, envLookup(valid))
	want := BackupS3{
		Endpoint: "https://s3.example.com", Region: "us-east-1", Bucket: "dumps", Prefix: "hub/backups/",
		AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "test-canary-secret", PathStyle: true,
	}
	if err != nil || cfg.BackupS3 == nil || *cfg.BackupS3 != want {
		t.Fatalf("bucket = %+v, %v", cfg.BackupS3, err)
	}
	cfg, err = LoadConfig(nil, envLookup(with(map[string]string{"WATCHET_BACKUP_S3_PATH_STYLE": "false", "WATCHET_BACKUP_S3_REGION": "eu-central-1"})))
	if err != nil || cfg.BackupS3.PathStyle || cfg.BackupS3.Region != "eu-central-1" {
		t.Fatalf("virtual-hosted bucket = %+v, %v", cfg.BackupS3, err)
	}
	// The region is whatever the provider calls it; it only has to fit into the signature's scope.
	for _, region := range []string{"auto", "EEUR", "fr-par", "Garage_1"} {
		cfg, err = LoadConfig(nil, envLookup(with(map[string]string{"WATCHET_BACKUP_S3_REGION": region})))
		if err != nil || cfg.BackupS3.Region != region {
			t.Errorf("region %q = %+v, %v", region, cfg.BackupS3, err)
		}
	}
	for key, value := range map[string]string{
		"WATCHET_BACKUP_S3_ENDPOINT": "ftp://s3.example.com", "WATCHET_BACKUP_S3_REGION": "eu/west-1",
		"WATCHET_BACKUP_S3_BUCKET": "Bad_Bucket", "WATCHET_BACKUP_S3_PREFIX": "../escape",
		"WATCHET_BACKUP_S3_ACCESS_KEY_ID": "key with\ttab", "WATCHET_BACKUP_S3_SECRET_ACCESS_KEY": "secret\n",
		"WATCHET_BACKUP_S3_PATH_STYLE": "maybe",
	} {
		_, err := LoadConfig(nil, envLookup(with(map[string]string{key: value})))
		if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "test-canary-secret") {
			t.Errorf("%s=%q: %v", key, value, err)
		}
	}
	for _, missing := range []string{"WATCHET_BACKUP_S3_BUCKET", "WATCHET_BACKUP_S3_ACCESS_KEY_ID", "WATCHET_BACKUP_S3_SECRET_ACCESS_KEY"} {
		if _, err := LoadConfig(nil, envLookup(with(map[string]string{missing: ""}))); err == nil || !strings.Contains(err.Error(), missing) {
			t.Errorf("without %s: %v", missing, err)
		}
	}
	if _, err := LoadConfig(nil, envLookup(with(map[string]string{"WATCHET_BACKUP_S3_ENDPOINT": ""}))); err == nil ||
		!strings.Contains(err.Error(), "WATCHET_BACKUP_S3_ENDPOINT") {
		t.Fatalf("bucket settings without an endpoint: %v", err)
	}
}

// TestS0_LOG_1_DefaultLogger: a package that logs through the slog default writes in the hub's format, masked. The test
// changes the default of the process, so it does not run in parallel.
func TestS0_LOG_1_DefaultLogger(t *testing.T) {
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	file := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	env := envLookup(map[string]string{
		"WATCHET_DATA_DIR": file, "WATCHET_LOG_FORMAT": "json", "WATCHET_ENCRYPTION_KEY": strings.Repeat("1", 64),
		"GOMEMLIMIT": "off", "GOGC": "off",
	})
	if code := Run(t.Context(), nil, env, nil, &output); code != 1 {
		t.Fatalf("the hub started in a file: %d, %s", code, output.String())
	}
	output.Reset()
	slog.Warn("fixture")
	if !strings.HasPrefix(output.String(), "{") || !strings.Contains(output.String(), `"msg":"fixture"`) {
		t.Fatalf("log line = %q", output.String())
	}
}

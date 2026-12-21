// Package app owns configuration and the hub lifecycle.
package app

import (
	"context"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	settingsapi "github.com/watchet-dev/watchet/internal/hub/settings/api"
	"github.com/watchet-dev/watchet/internal/hub/sites"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

// Config holds effective configuration. Source records its provenance by environment key.
type Config struct {
	HTTP, DataDir, PublicURL, MachineURL string
	EncryptionKey, EncryptionKeysOld     string
	LogLevel, LogFormat                  string
	TrustedProxies                       []netip.Prefix
	Dev                                  bool
	MetricsToken, HeartbeatURL           string
	MinFreeMB                            uint64
	BackupMinKeepDays, BackupMinKeepLast int
	BackupTrashDays                      int
	BackupMinFreeGB                      uint64
	// BackupS3 is the hub backup bucket; nil keeps dumps on the hub disk (S14-CFG-1).
	BackupS3          *BackupS3
	TelegramAPIURL    string
	ChecksConcurrency int
	GOMEMLIMIT, GOGC  string
	Source            map[string]string
	// TestAgentRelease is supplied by in-process tests only. LoadConfig never sets it.
	TestAgentRelease string
	// TestLightHashing makes password hashing cheap (auth.NewLightHashing); in-process tests only, LoadConfig never
	// sets it.
	TestLightHashing bool
	// NetDial replaces the netcheck dialer; tests set it, LoadConfig never does.
	NetDial func(ctx context.Context, network, address string) (net.Conn, error)
	// TestDomainLookup replaces the domain registries; in-process tests only, LoadConfig never sets it.
	TestDomainLookup sites.DomainLookup
	// TestSMTP replaces the dialer and the trusted roots of email sends; in-process tests only, LoadConfig never
	// sets it.
	TestSMTP email.Network
}

// BackupS3 is the hub backup bucket of WATCHET_BACKUP_S3_* (S14-CFG-1).
type BackupS3 struct {
	Endpoint, Region, Bucket, Prefix string
	AccessKeyID, SecretAccessKey     string
	PathStyle                        bool
}

// display says how GET /system shows a config value (S0-OBS-3). Every key states one: configKey literals are
// positional, so a new key cannot be added without choosing, and the zero value is shown as set/unset.
type display int

const (
	showSet   display = iota // "set" or "unset"; also any key whose display was left at zero
	showValue                // the value as is
	showHost                 // the URL's host only
)

type configKey struct {
	env, flag, value string
	show             display
}

var configKeys = []configKey{
	{"WATCHET_HTTP", "http", "127.0.0.1:8090", showValue},
	{"WATCHET_DATA_DIR", "dir", "./wt_data", showValue},
	{"WATCHET_PUBLIC_URL", "public-url", "", showValue},
	{"WATCHET_MACHINE_URL", "machine-url", "", showValue},
	{"WATCHET_ENCRYPTION_KEY", "", "", showSet},
	{"WATCHET_ENCRYPTION_KEYS_OLD", "", "", showSet},
	{"WATCHET_LOG_LEVEL", "log-level", "info", showValue},
	{"WATCHET_LOG_FORMAT", "log-format", "text", showValue},
	{"WATCHET_TRUSTED_PROXIES", "", "127.0.0.1/32,::1/128", showValue},
	{"WATCHET_DEV", "dev", "false", showValue},
	{"WATCHET_METRICS_TOKEN", "", "", showSet},
	{"WATCHET_HEARTBEAT_URL", "", "", showHost},
	{"WATCHET_MIN_FREE_MB", "", "512", showValue},
	{"WATCHET_BACKUP_MIN_KEEP_DAYS", "", "14", showValue},
	{"WATCHET_BACKUP_MIN_KEEP_LAST", "", "3", showValue},
	{"WATCHET_BACKUP_TRASH_DAYS", "", "30", showValue},
	{"WATCHET_BACKUP_MIN_FREE_GB", "", "5", showValue},
	{"WATCHET_BACKUP_S3_ENDPOINT", "", "", showValue},
	{"WATCHET_BACKUP_S3_REGION", "", "us-east-1", showValue},
	{"WATCHET_BACKUP_S3_BUCKET", "", "", showValue},
	{"WATCHET_BACKUP_S3_PREFIX", "", "", showValue},
	{"WATCHET_BACKUP_S3_ACCESS_KEY_ID", "", "", showSet},
	{"WATCHET_BACKUP_S3_SECRET_ACCESS_KEY", "", "", showSet},
	{"WATCHET_BACKUP_S3_PATH_STYLE", "", "true", showValue},
	{"WATCHET_TELEGRAM_API_URL", "", "", showValue},
	{"WATCHET_CHECKS_CONCURRENCY", "", "8", showValue},
	{"GOMEMLIMIT", "", "80MiB", showValue},
	{"GOGC", "", "50", showValue},
}

// LoadConfig parses the environment supplied by the caller and the serve flags.
func LoadConfig(args []string, env func(string) (string, bool)) (Config, error) {
	cfg := Config{Source: make(map[string]string)}
	values, usedNames := make(map[string]string), make(map[string]string)
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flagKeys := make(map[string]string)
	for _, item := range configKeys {
		value, source := item.value, "default"
		if v, ok := env(item.env); ok {
			value, source = v, "env"
		}
		cfg.Source[item.env], values[item.env], usedNames[item.env] = source, value, item.env
		if item.flag == "dev" {
			flags.Bool(item.flag, false, "")
		} else if item.flag != "" {
			flags.String(item.flag, "", "")
		}
		flagKeys[item.flag] = item.env
	}
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() != 0 {
		return Config{}, errors.New("serve takes flags only")
	}
	flags.Visit(func(f *flag.Flag) {
		key := flagKeys[f.Name]
		values[key], cfg.Source[key], usedNames[key] = f.Value.String(), "flag", "--"+f.Name
	})

	invalid := func(key, rule string) (Config, error) {
		return Config{}, fmt.Errorf("%s: %s", usedNames[key], rule)
	}
	cfg.HTTP, cfg.DataDir = values["WATCHET_HTTP"], values["WATCHET_DATA_DIR"]
	if _, port, err := net.SplitHostPort(cfg.HTTP); err != nil || !validPort(port) {
		return invalid("WATCHET_HTTP", "expected host:port with port 1–65535")
	}
	var err error
	cfg.Dev, err = strconv.ParseBool(values["WATCHET_DEV"])
	if err != nil {
		return invalid("WATCHET_DEV", "expected a boolean")
	}
	for _, key := range []string{"WATCHET_PUBLIC_URL", "WATCHET_MACHINE_URL"} {
		if values[key] == "" {
			continue
		}
		normalized, err := NormalizeOrigin(values[key], cfg.Dev)
		if err != nil {
			return invalid(key, err.Error())
		}
		values[key] = normalized
	}
	cfg.PublicURL, cfg.MachineURL = values["WATCHET_PUBLIC_URL"], values["WATCHET_MACHINE_URL"]
	cfg.EncryptionKey, cfg.EncryptionKeysOld = values["WATCHET_ENCRYPTION_KEY"], values["WATCHET_ENCRYPTION_KEYS_OLD"]
	if cfg.EncryptionKey != "" && !validHexKey(cfg.EncryptionKey) {
		return invalid("WATCHET_ENCRYPTION_KEY", "expected 64 hex characters")
	}
	if !validOldKeys(cfg.EncryptionKey, cfg.EncryptionKeysOld) {
		return invalid("WATCHET_ENCRYPTION_KEYS_OLD", "expected at most 15 distinct comma-separated 64-character hex keys, excluding the active key")
	}
	cfg.LogLevel, cfg.LogFormat = values["WATCHET_LOG_LEVEL"], values["WATCHET_LOG_FORMAT"]
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, cfg.LogLevel) {
		return invalid("WATCHET_LOG_LEVEL", "expected debug, info, warn or error")
	}
	if cfg.LogFormat != "text" && cfg.LogFormat != "json" {
		return invalid("WATCHET_LOG_FORMAT", "expected text or json")
	}
	cfg.TrustedProxies, err = parseProxies(values["WATCHET_TRUSTED_PROXIES"])
	if err != nil {
		return invalid("WATCHET_TRUSTED_PROXIES", "expected comma-separated IPs or CIDRs, or none")
	}
	cfg.MetricsToken = values["WATCHET_METRICS_TOKEN"]
	if cfg.MetricsToken != "" && (len(cfg.MetricsToken) < 32 || strings.ContainsFunc(cfg.MetricsToken, func(c rune) bool { return c <= ' ' || c > '~' })) {
		return invalid("WATCHET_METRICS_TOKEN", "expected at least 32 printable ASCII characters without spaces")
	}
	cfg.HeartbeatURL = values["WATCHET_HEARTBEAT_URL"]
	if cfg.HeartbeatURL != "" {
		u, err := url.Parse(cfg.HeartbeatURL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && (!cfg.Dev || u.Scheme != "http")) {
			return invalid("WATCHET_HEARTBEAT_URL", "expected an absolute HTTPS URL (HTTP requires --dev)")
		}
	}
	cfg.MinFreeMB, err = strconv.ParseUint(values["WATCHET_MIN_FREE_MB"], 10, 64)
	if err != nil || cfg.MinFreeMB > 1048576 {
		return invalid("WATCHET_MIN_FREE_MB", "expected an integer from 0 to 1048576")
	}
	for _, option := range []struct {
		key  string
		dest *int
		max  int
	}{
		{"WATCHET_BACKUP_MIN_KEEP_DAYS", &cfg.BackupMinKeepDays, 365},
		{"WATCHET_BACKUP_MIN_KEEP_LAST", &cfg.BackupMinKeepLast, 100},
		{"WATCHET_BACKUP_TRASH_DAYS", &cfg.BackupTrashDays, 365},
	} {
		value, err := strconv.Atoi(values[option.key])
		if err != nil || value < 1 || value > option.max {
			return invalid(option.key, fmt.Sprintf("expected an integer from 1 to %d", option.max))
		}
		*option.dest = value
	}
	cfg.BackupMinFreeGB, err = strconv.ParseUint(values["WATCHET_BACKUP_MIN_FREE_GB"], 10, 64)
	if err != nil || cfg.BackupMinFreeGB < 1 || cfg.BackupMinFreeGB > 100000 {
		return invalid("WATCHET_BACKUP_MIN_FREE_GB", "expected an integer from 1 to 100000")
	}
	if cfg.BackupMinFreeGB*1024 <= cfg.MinFreeMB {
		return invalid("WATCHET_BACKUP_MIN_FREE_GB", "must exceed WATCHET_MIN_FREE_MB after conversion to MiB")
	}
	if cfg.BackupS3, err = loadBackupS3(values, cfg.Source, usedNames); err != nil {
		return Config{}, err
	}
	if cfg.TelegramAPIURL, err = telegram.NormalizeAPIURL(values["WATCHET_TELEGRAM_API_URL"]); err != nil {
		return invalid("WATCHET_TELEGRAM_API_URL", "expected an absolute HTTPS URL, or HTTP on a loopback host")
	}
	cfg.ChecksConcurrency, err = strconv.Atoi(values["WATCHET_CHECKS_CONCURRENCY"])
	if err != nil || cfg.ChecksConcurrency < 1 || cfg.ChecksConcurrency > 64 {
		return invalid("WATCHET_CHECKS_CONCURRENCY", "expected an integer from 1 to 64")
	}
	cfg.GOMEMLIMIT, cfg.GOGC = values["GOMEMLIMIT"], values["GOGC"]
	return cfg, nil
}

var backupS3Keys = []string{
	"WATCHET_BACKUP_S3_REGION", "WATCHET_BACKUP_S3_BUCKET", "WATCHET_BACKUP_S3_PREFIX", "WATCHET_BACKUP_S3_ACCESS_KEY_ID",
	"WATCHET_BACKUP_S3_SECRET_ACCESS_KEY", "WATCHET_BACKUP_S3_PATH_STYLE",
}

// loadBackupS3 reads the hub bucket; any of its variables without an endpoint is an error (S14-CFG-1).
func loadBackupS3(values, source, names map[string]string) (*BackupS3, error) {
	invalid := func(key, rule string) (*BackupS3, error) { return nil, fmt.Errorf("%s: %s", names[key], rule) }
	if values["WATCHET_BACKUP_S3_ENDPOINT"] == "" {
		for _, key := range backupS3Keys {
			if source[key] == "env" {
				return invalid(key, "is set only with WATCHET_BACKUP_S3_ENDPOINT")
			}
		}
		return nil, nil
	}
	out := &BackupS3{
		Endpoint: values["WATCHET_BACKUP_S3_ENDPOINT"], Region: values["WATCHET_BACKUP_S3_REGION"],
		Bucket: values["WATCHET_BACKUP_S3_BUCKET"], AccessKeyID: values["WATCHET_BACKUP_S3_ACCESS_KEY_ID"],
		SecretAccessKey: values["WATCHET_BACKUP_S3_SECRET_ACCESS_KEY"],
	}
	var ok bool
	switch {
	case !s3.ValidEndpoint(out.Endpoint, true):
		return invalid("WATCHET_BACKUP_S3_ENDPOINT", "expected an https:// or http:// URL with a host and nothing else")
	case !s3.ValidRegion(out.Region):
		return invalid("WATCHET_BACKUP_S3_REGION", "expected 1 to 64 characters without spaces or slashes")
	case !s3.ValidBucket(out.Bucket):
		return invalid("WATCHET_BACKUP_S3_BUCKET", "expected an S3 bucket name of 3 to 63 characters")
	case !s3.Printable(out.AccessKeyID, 128):
		return invalid("WATCHET_BACKUP_S3_ACCESS_KEY_ID", "expected 1 to 128 printable characters")
	case !s3.Printable(out.SecretAccessKey, 256):
		return invalid("WATCHET_BACKUP_S3_SECRET_ACCESS_KEY", "expected 1 to 256 printable characters")
	}
	if out.Prefix, ok = s3.CleanPrefix(values["WATCHET_BACKUP_S3_PREFIX"]); !ok {
		return invalid("WATCHET_BACKUP_S3_PREFIX", "expected up to 256 printable characters, no leading / and no . or .. segment")
	}
	pathStyle, err := strconv.ParseBool(values["WATCHET_BACKUP_S3_PATH_STYLE"])
	if err != nil {
		return invalid("WATCHET_BACKUP_S3_PATH_STYLE", "expected true or false")
	}
	out.PathStyle = pathStyle
	return out, nil
}

func validPort(s string) bool {
	port, err := strconv.ParseUint(s, 10, 16)
	return err == nil && port > 0
}

func validHexKey(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil
}

func validOldKeys(active, old string) bool {
	if old == "" {
		return true
	}
	keys := strings.Split(strings.ToLower(old), ",")
	if len(keys) > 15 {
		return false
	}
	seen := map[string]bool{strings.ToLower(active): true}
	for _, key := range keys {
		if !validHexKey(key) || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func parseProxies(s string) ([]netip.Prefix, error) {
	if s == "none" {
		return nil, nil
	}
	var out []netip.Prefix
	for _, entry := range strings.Split(s, ",") {
		entry = strings.TrimSpace(entry)
		if ip, err := netip.ParseAddr(entry); err == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			out = append(out, netip.PrefixFrom(ip, ip.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return nil, err
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

// NormalizeOrigin validates and normalizes a hub origin.
func NormalizeOrigin(raw string, dev bool) (string, error) {
	const rule = "expected an HTTP(S) origin without credentials, path, query or fragment"
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New(rule)
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if strings.HasSuffix(u.Host, ":") || (port != "" && !validPort(port)) {
		return "", errors.New("origin port must be within 1–65535")
	}
	ip, ipErr := netip.ParseAddr(host)
	if (strings.Contains(host, ":") || strings.HasPrefix(u.Host, "[")) && (ipErr != nil || !ip.Is6() || ip.Zone() != "") {
		return "", errors.New(rule)
	}
	if u.Scheme == "http" && !dev && !proto.PlainAllowed(u) {
		return "", errors.New("HTTP requires a loopback, private or Tailscale host, or --dev")
	}
	if port != "" {
		port = strings.TrimLeft(port, "0")
	}
	if port == "443" && u.Scheme == "https" || port == "80" && u.Scheme == "http" {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if ip.Is6() {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}

// ApplySettings fills in effective URL values after reading the settings row.
func (c *Config) ApplySettings(public, machine string) error {
	for _, item := range []struct {
		key, raw string
		dest     *string
	}{
		{"WATCHET_PUBLIC_URL", public, &c.PublicURL},
		{"WATCHET_MACHINE_URL", machine, &c.MachineURL},
	} {
		if *item.dest != "" || item.raw == "" {
			continue
		}
		normalized, err := NormalizeOrigin(item.raw, c.Dev)
		if err != nil {
			return fmt.Errorf("stored %s: %w", item.key, err)
		}
		*item.dest, c.Source[item.key] = normalized, "settings"
	}
	if c.MachineURL == "" {
		c.MachineURL = c.PublicURL
	}
	return nil
}

func (c Config) applyMemory(setLimit func(int64), setGC func(int)) {
	if c.Source["GOMEMLIMIT"] == "default" {
		setLimit(80 << 20)
	}
	if c.Source["GOGC"] == "default" {
		setGC(50)
	}
}

func newLogger(c Config, out io.Writer) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(c.LogLevel))
	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler = slog.NewTextHandler(out, opts)
	if c.LogFormat == "json" {
		handler = slog.NewJSONHandler(out, opts)
	}
	return slog.New(redact.NewHandler(handler))
}

type logOutput struct {
	mu  sync.Mutex
	out io.Writer
}

func (o *logOutput) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.out.Write(data)
}

func newApp(cfg Config, c clock.Clock, out io.Writer) *App {
	writer := &logOutput{out: out}
	log := newLogger(cfg, writer)
	// The first-run hint is shown even when the log level hides info lines.
	notice := log
	if cfg.LogLevel == "warn" || cfg.LogLevel == "error" {
		noticeConfig := cfg
		noticeConfig.LogLevel = "info"
		notice = newLogger(noticeConfig, writer)
	}
	return &App{Config: cfg, Clock: c, Log: log, notice: notice, Started: c.Now()}
}

func (c Config) logEffective(log *slog.Logger, environ []string) {
	redact.Secret(c.MetricsToken, c.EncryptionKey, c.EncryptionKeysOld, c.HeartbeatURL)
	redact.Secret(strings.Split(c.EncryptionKeysOld, ",")...)
	heartbeatHost := ""
	if c.HeartbeatURL != "" {
		heartbeat, _ := url.Parse(c.HeartbeatURL)
		redact.Secret(heartbeat.Path, heartbeat.EscapedPath())
		heartbeatHost = heartbeat.Host
	}
	var unknown []string
	for _, item := range environ {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "WATCHET_") && c.Source[key] == "" {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		log.Warn("unknown WATCHET variables", "keys", unknown)
	}
	log.Info("effective config",
		"http", c.HTTP, "data_dir", c.DataDir, "public_url", c.PublicURL, "machine_url", c.MachineURL,
		"log_level", c.LogLevel, "log_format", c.LogFormat, "trusted_proxies", c.TrustedProxies,
		"dev", c.Dev, "min_free_mb", c.MinFreeMB, "gomemlimit", c.GOMEMLIMIT, "gogc", c.GOGC,
		"backup_min_keep_days", c.BackupMinKeepDays, "backup_min_keep_last", c.BackupMinKeepLast,
		"backup_trash_days", c.BackupTrashDays, "backup_min_free_gb", c.BackupMinFreeGB,
		"backup_s3_bucket", backupBucketName(c.BackupS3),
		"key_status", setStatus(c.EncryptionKey), "old_keys_status", setStatus(c.EncryptionKeysOld),
		"metrics_token_status", setStatus(c.MetricsToken), "heartbeat_host", heartbeatHost, "telegram_api_url", c.TelegramAPIURL)
}

func backupBucketName(b *BackupS3) string {
	if b == nil {
		return "none"
	}
	return b.Bucket + " at " + b.Endpoint
}

func setStatus(value string) string {
	if value == "" {
		return "unset"
	}
	return "set"
}

func (a *App) systemConfig() []settingsapi.ConfigEntry {
	c := a.Config
	public, machine := a.origins()
	proxies := make([]string, 0, len(c.TrustedProxies))
	for _, p := range c.TrustedProxies {
		proxies = append(proxies, p.String())
	}
	if len(proxies) == 0 {
		proxies = append(proxies, "none")
	}
	// Raw values; each key's display decides what leaves this function.
	values := map[string]string{
		"WATCHET_HTTP": c.HTTP, "WATCHET_DATA_DIR": c.DataDir,
		"WATCHET_PUBLIC_URL": public, "WATCHET_MACHINE_URL": machine,
		"WATCHET_ENCRYPTION_KEY": c.EncryptionKey, "WATCHET_ENCRYPTION_KEYS_OLD": c.EncryptionKeysOld,
		"WATCHET_LOG_LEVEL": c.LogLevel, "WATCHET_LOG_FORMAT": c.LogFormat,
		"WATCHET_TRUSTED_PROXIES": strings.Join(proxies, ","), "WATCHET_DEV": strconv.FormatBool(c.Dev),
		"WATCHET_METRICS_TOKEN": c.MetricsToken, "WATCHET_HEARTBEAT_URL": c.HeartbeatURL,
		"WATCHET_MIN_FREE_MB": strconv.FormatUint(c.MinFreeMB, 10), "WATCHET_TELEGRAM_API_URL": c.TelegramAPIURL, "GOMEMLIMIT": c.GOMEMLIMIT, "GOGC": c.GOGC,
		"WATCHET_CHECKS_CONCURRENCY":   strconv.Itoa(c.ChecksConcurrency),
		"WATCHET_BACKUP_MIN_KEEP_DAYS": strconv.Itoa(c.BackupMinKeepDays),
		"WATCHET_BACKUP_MIN_KEEP_LAST": strconv.Itoa(c.BackupMinKeepLast),
		"WATCHET_BACKUP_TRASH_DAYS":    strconv.Itoa(c.BackupTrashDays),
		"WATCHET_BACKUP_MIN_FREE_GB":   strconv.FormatUint(c.BackupMinFreeGB, 10),
	}
	if s := c.BackupS3; s != nil {
		values["WATCHET_BACKUP_S3_ENDPOINT"], values["WATCHET_BACKUP_S3_REGION"] = s.Endpoint, s.Region
		values["WATCHET_BACKUP_S3_BUCKET"], values["WATCHET_BACKUP_S3_PREFIX"] = s.Bucket, s.Prefix
		values["WATCHET_BACKUP_S3_ACCESS_KEY_ID"], values["WATCHET_BACKUP_S3_SECRET_ACCESS_KEY"] = s.AccessKeyID, s.SecretAccessKey
		values["WATCHET_BACKUP_S3_PATH_STYLE"] = strconv.FormatBool(s.PathStyle)
	}
	entries := make([]settingsapi.ConfigEntry, 0, len(configKeys))
	for _, key := range configKeys {
		source := c.Source[key.env]
		if source == "default" && values[key.env] != "" && (key.env == "WATCHET_PUBLIC_URL" || key.env == "WATCHET_MACHINE_URL") {
			source = "settings"
		}
		entries = append(entries, settingsapi.ConfigEntry{Key: key.env, Value: redact.String(shownValue(key.show, values[key.env])), Source: source})
	}
	return entries
}

// shownValue applies a key's display to its raw value.
func shownValue(show display, raw string) string {
	switch show {
	case showValue:
		return raw
	case showHost:
		if raw == "" {
			return ""
		}
		if u, err := url.Parse(raw); err == nil {
			return u.Host
		}
		return setStatus(raw)
	default:
		return setStatus(raw)
	}
}

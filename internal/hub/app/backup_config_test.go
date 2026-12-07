package app

import (
	"strconv"
	"strings"
	"testing"
)

func TestS5_CFG_1_BackupConfig(t *testing.T) {
	for _, tc := range []struct {
		key      string
		def, max int
		value    func(Config) string
	}{
		{"WATCHET_BACKUP_MIN_KEEP_DAYS", 14, 365, func(c Config) string { return strconv.Itoa(c.BackupMinKeepDays) }},
		{"WATCHET_BACKUP_MIN_KEEP_LAST", 3, 100, func(c Config) string { return strconv.Itoa(c.BackupMinKeepLast) }},
		{"WATCHET_BACKUP_TRASH_DAYS", 30, 365, func(c Config) string { return strconv.Itoa(c.BackupTrashDays) }},
		{"WATCHET_BACKUP_MIN_FREE_GB", 5, 100000, func(c Config) string { return strconv.FormatUint(c.BackupMinFreeGB, 10) }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			for _, value := range []string{"", "1", strconv.Itoa(tc.max), "0", strconv.Itoa(tc.max + 1), "invalid"} {
				t.Run(value, func(t *testing.T) {
					env, want, source := map[string]string{}, tc.def, "default"
					if value != "" {
						env[tc.key], source = value, "env"
						want, _ = strconv.Atoi(value)
					}
					cfg, err := LoadConfig(nil, envLookup(env))
					if want < 1 || want > tc.max {
						if err == nil || !strings.Contains(err.Error(), tc.key) {
							t.Fatalf("expected error naming %s, got %v", tc.key, err)
						}
						return
					}
					got := tc.value(cfg)
					if err != nil || cfg.Source[tc.key] != source || got != strconv.Itoa(want) {
						t.Fatalf("expected %d from %s, got %s (%v)", want, source, got, err)
					}
				})
			}
		})
	}
	for _, floor := range []string{"1023", "1024", "1025"} {
		_, err := LoadConfig(nil, envLookup(map[string]string{
			"WATCHET_MIN_FREE_MB": floor, "WATCHET_BACKUP_MIN_FREE_GB": "1",
		}))
		if floor == "1023" && err != nil ||
			floor != "1023" && (err == nil || !strings.Contains(err.Error(), "WATCHET_BACKUP_MIN_FREE_GB")) {
			t.Errorf("backup reserve 1 GiB and disk floor %s MiB: %v", floor, err)
		}
	}
}

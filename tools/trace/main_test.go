package main

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"
)

const requirement = "- **S0-DB-1** Write a row.\n"

func TestTrace(t *testing.T) {
	t.Parallel()
	passed := "{\"Action\":\"pass\",\"Package\":\"test\",\"Test\":\"TestS0_DB_1\"}\n"
	for _, tc := range []struct {
		name, spec, readme, evidence, results, prefix, except, want string
		release, fail                                               bool
	}{
		{name: "S0-TRC-1 duplicate", spec: requirement + requirement, want: "spec.md:1", fail: true},
		{name: "S0-TRC-2 unknown document reference", spec: requirement + "See S0-DB-2.", results: passed, want: "undefined S0-DB-2", fail: true},
		{name: "S0-TRC-2 unknown test reference", spec: requirement, results: strings.ReplaceAll(passed, "DB_1", "DB_2"), want: "undefined S0-DB-2", fail: true},
		{name: "S0-TRC-2 unknown evidence reference", spec: requirement, results: passed, evidence: "| S0-DB-2 | pass | 2026-11-24 | abc1234 |", want: "undefined S0-DB-2", fail: true},
		{name: "S0-TRC-3 pass", spec: requirement, results: passed, want: "S0-DB-1 passed"},
		{name: "S0-TRC-3 missing", spec: requirement, want: "S0-DB-1 uncovered", fail: true},
		{name: "S0-TRC-3 fail", spec: requirement, results: passed + strings.ReplaceAll(passed, "pass", "fail"), want: "S0-DB-1 failed or skipped", fail: true},
		{name: "S0-TRC-3 skip", spec: requirement, results: strings.ReplaceAll(passed, "pass", "skip"), want: "S0-DB-1 failed or skipped", fail: true},
		{name: "S0-TRC-3 missing where its tests do not run", spec: requirement, except: "S0-DB-1", want: "S0-DB-1 not tested here"},
		{name: "S0-TRC-3 fail in spite of the exception", spec: requirement, results: strings.ReplaceAll(passed, "pass", "fail"), except: "S0-DB-1", want: "S0-DB-1 failed or skipped", fail: true},
		{name: "S0-TRC-3 exception of a tested ID", spec: requirement, results: passed, except: "S0-DB-1", want: "S0-DB-1 passed, but -except", fail: true},
		{name: "S0-TRC-3 exception of an unknown ID", spec: requirement, results: passed, except: "S0-DB-2", want: "-except: undefined S0-DB-2", fail: true},
		{name: "S0-TRC-3 exception of another ID", spec: requirement + "- **S0-DB-10** Other.\n", except: "S0-DB-10", want: "S0-DB-1 uncovered", fail: true},
		{name: "S0-TRC-4 pending", spec: "- **S0-DB-1** Measure. [pi]\n", want: "S0-DB-1 pending"},
		{name: "S0-TRC-4 inline Pi tag", spec: "- **S0-DB-1** Measure on the Pi `[pi]`; record the result.\n", want: "S0-DB-1 pending [pi]"},
		{name: "S0-TRC-4 inline release gate", spec: "- **S0-DB-1** Measure on the Pi `[pi]`. CI runs it too.\n", release: true, want: "S0-DB-1 pending [pi]", fail: true},
		{name: "S0-TRC-4 release", spec: "- **S0-DB-1** Measure. [manual]\n", release: true, want: "S0-DB-1 pending", fail: true},
		{name: "S0-TRC-4 incomplete row", spec: "- **S0-DB-1** Measure. [manual]\n", evidence: "## Manual checks\n| S0-DB-1 | steps | yes | 2026-11-24 | |", release: true, want: "S0-DB-1 pending", fail: true},
		{name: "S0-TRC-4 recorded", spec: "- **S0-DB-1** Measure. [manual]\n", evidence: "## Manual checks\n| S0-DB-1 | steps | yes | 2026-11-24 | abc1234 |", release: true, want: "S0-DB-1 evidenced"},
		{name: "S0-TRC-4 review", spec: "- **S0-DB-1** Review. [review]\n", want: "S0-DB-1 review"},
		{name: "S0-TRC-4 out", spec: "- **S0-DB-1** Out. [out]\n"},
		{name: "S0-TRC-5 heading", spec: "## SQLite: Write & Read\n", readme: "[valid](docs/spec/impl/spec.md#sqlite-write--read)"},
		{name: "S0-TRC-5 missing anchor", readme: "[broken](docs/spec/impl/spec.md#wrong)", want: "missing heading", fail: true},
		{name: "S0-TRC-5 missing file", readme: "[broken](docs/missing.md)", want: "missing file", fail: true},
		{name: "S0-TRC-6 prefix", spec: requirement + "- **S0-ARCH-1** Other.\n", results: passed, prefix: "S0-DB-,S0-MIG-", want: "S0-DB-1 passed"},
		{name: "S0-TRC-6 exact ID", spec: requirement + "- **S0-DB-10** Other.\n", results: passed, prefix: "S0-DB-1", want: "S0-DB-1 passed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := fstest.MapFS{
				"docs/spec/impl/spec.md":   {Data: []byte(tc.spec)},
				"docs/evidence/stage-0.md": {Data: []byte(tc.evidence)},
				"README.md":                {Data: []byte(tc.readme)},
				"results.json":             {Data: []byte(tc.results)},
			}
			var out bytes.Buffer
			err := run(files, options{results: []string{"results.json"}, prefixes: strings.Split(tc.prefix, ","), except: list(tc.except), release: tc.release}, &out)
			if (err != nil) != tc.fail || !strings.Contains(out.String(), tc.want) || (tc.prefix != "" && strings.Contains(out.String(), "S0-ARCH-1")) {
				t.Fatalf("error = %v, report = %q", err, out.String())
			}
		})
	}
}

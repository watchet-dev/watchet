package archtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const root = "../.."

func TestArchitecture(t *testing.T) {
	t.Parallel()
	rules := []string{"S0-ARCH-1", "S0-ARCH-2", "S0-ARCH-3", "S0-ARCH-4", "S0-ARCH-5", "S0-ARCH-6", "S0-ARCH-7", "S0-ARCH-8", "S0-ARCH-9"}
	findings, err := inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		t.Run(rule, func(t *testing.T) {
			for _, finding := range findings[rule] {
				t.Error(finding)
			}
		})
	}
}

func TestS0_ARCH_10_AgentDependencies(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "./cmd/agent")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for pkg := range strings.Lines(string(out)) {
		pkg = strings.TrimSpace(pkg)
		if strings.Contains(pkg, "/internal/hub/") || pkg == "database/sql" || strings.HasPrefix(pkg, "modernc.org/sqlite") {
			t.Errorf("cmd/agent depends on %s", pkg)
		}
	}
}

// mitFolders are the folders licensed under MIT; everything else in the module is AGPL-3.0.
var mitFolders = []string{"cmd/agent", "internal/agent", "internal/proto", "internal/clock", "internal/redact", "internal/version"}

func TestS0_ARCH_12_AgentStaysMIT(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if .Module}}{{if .Module.Main}}{{.ImportPath}} {{.Module.Path}}{{end}}{{end}}", "./cmd/agent")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for line := range strings.Lines(string(out)) {
		pkg, module, _ := strings.Cut(strings.TrimSpace(line), " ")
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		if !slices.ContainsFunc(mitFolders, func(dir string) bool { return rel == dir || strings.HasPrefix(rel, dir+"/") }) {
			t.Errorf("cmd/agent links %s, which is outside the MIT folders", rel)
		}
	}
}

// workflowWrites lists the workflows and the token permissions their jobs may hold (S0-CI-2).
var workflowWrites = map[string][]string{"ci.yml": nil, "release.yml": {"contents", "packages"}}

func TestS0_CI_2_Workflows(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(root + "/.github/workflows/*.y*ml")
	var names []string
	for _, file := range files {
		names = append(names, filepath.Base(file))
	}
	if err != nil || !slices.Equal(names, []string{"ci.yml", "release.yml"}) {
		t.Fatalf("workflow files = %v, error = %v; want ci.yml and release.yml", names, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range inspectWorkflow(string(data), workflowWrites[filepath.Base(file)]) {
			t.Errorf("%s:%s", file, problem)
		}
	}
}

func TestS0_CI_3_CoverageGate(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", `
		profile="$1/coverage.out"
		others() {
			for pkg in hub/auth hub/access hub/secrets hub/httpx hub/errtrack; do
				printf 'github.com/watchet-dev/watchet/internal/%s/x.go:1.1,2.1 1 1\n' "$pkg"
			done
		}
		{ printf 'mode: count\n'; others; printf 'github.com/watchet-dev/watchet/internal/redact/x.go:1.1,2.1 80 1\ngithub.com/watchet-dev/watchet/internal/redact/x.go:3.1,4.1 20 0\n'; } > "$profile"
		if sh tools/coverage.sh "$profile"; then exit 1; fi
		printf 'mode: count\ngithub.com/watchet-dev/watchet/internal/redact/x.go:1.1,2.1 85 1\ngithub.com/watchet-dev/watchet/internal/redact/x.go:3.1,4.1 15 0\n' > "$profile"
		if sh tools/coverage.sh "$profile" | grep -q 'internal/hub/auth missing'; then :; else exit 1; fi
		if sh tools/coverage.sh "$profile"; then exit 1; fi
		{ printf 'mode: count\n'; others; printf 'github.com/watchet-dev/watchet/internal/redact/x.go:1.1,2.1 85 1\ngithub.com/watchet-dev/watchet/internal/redact/x.go:3.1,4.1 15 0\n'; } > "$profile"
		printf 'github.com/watchet-dev/watchet/internal/redact/x.go:1.1,2.1 85 0\ngithub.com/watchet-dev/watchet/internal/redact/x.go:3.1,4.1 15 0\n' >> "$profile"
		sh tools/coverage.sh "$profile"
	`, "coverage-test", t.TempDir())
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "80.00") {
		t.Fatalf("coverage gate: %v\n%s", err, out)
	}
}

func TestS0_CI_2_WorkflowRules(t *testing.T) {
	t.Parallel()
	const head = "on:\n  push:\n\npermissions:\n  contents: read\n\njobs:\n  release:\n"
	for _, tc := range []struct {
		name   string
		body   string
		writes []string
		want   []string
	}{
		{"job writes it may hold", head + "    permissions:\n      contents: write\n      packages: write\n", []string{"contents", "packages"}, nil},
		{"a write it may not hold", head + "    permissions:\n      packages: write\n", nil, []string{"10: unexpected packages write permission"}},
		{"a default write", "on:\n  push:\n\npermissions:\n  contents: write\n", []string{"contents"}, []string{"5: unexpected contents write permission", "1: missing default contents: read permission"}},
		{"an action by tag", head + "    steps:\n      - uses: actions/checkout@v4\n", nil, []string{"10: action must be pinned: actions/checkout@v4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := inspectWorkflow(tc.body, tc.writes); !slices.Equal(got, tc.want) {
				t.Fatalf("problems = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestS8_REL_1_ReleaseOnlyOnVersionTags(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(root + "/.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"push:", "tags: ['v[0-9]+.[0-9]+.[0-9]+']"}
	if got := workflowTriggers(string(data)); !slices.Equal(got, want) {
		t.Fatalf("release.yml triggers = %q, want only %q", got, want)
	}
}

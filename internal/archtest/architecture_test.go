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

func TestS0_CI_2_Workflows(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(root + "/.github/workflows/*.y*ml")
	if err != nil || !slices.Contains(files, root+"/.github/workflows/ci.yml") {
		t.Fatalf("workflow files = %v, error = %v; ci.yml is missing", files, err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		if name != "ci.yml" && name != "deploy.yml" {
			t.Errorf("%s: only ci.yml and deploy.yml are allowed", file)
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range inspectWorkflow(string(data), name == "deploy.yml") {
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

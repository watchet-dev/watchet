package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestS8_LIC_1_AgentFileCurrent(t *testing.T) {
	agent, _, err := generate("../..", false)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../../" + agentFile)
	if err != nil {
		t.Fatal(err)
	}
	if agent != string(committed) {
		t.Fatalf("%s is out of date: run `make web && go run ./tools/notices`", agentFile)
	}
}

func TestS8_LIC_2_HubGoPartCurrent(t *testing.T) {
	_, hub, err := generate("../..", false)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../../" + hubFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(committed), hub) {
		t.Fatalf("the Go part of %s is out of date: run `make web && go run ./tools/notices`", hubFile)
	}
	for _, text := range []string{"GNU AFFERO GENERAL PUBLIC LICENSE", "MIT License", "modernc.org/sqlite: SQLITE-LICENSE", "## Web interface"} {
		if !strings.Contains(string(committed), text) {
			t.Errorf("%s lacks %q", hubFile, text)
		}
	}
}

func TestS8_LIC_3_Generate(t *testing.T) {
	root := fakeRepo(t)
	agent, hub, err := generate(root, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Watchet: cmd/agent/LICENSE", "MIT text", "Go: LICENSE"} {
		if !strings.Contains(agent, text) {
			t.Errorf("agent file lacks %q", text)
		}
	}
	if strings.Contains(agent, "Dep license") || strings.Contains(agent, "AGPL text") {
		t.Error("agent file holds licenses of software it does not contain")
	}
	for _, text := range []string{
		"Watchet: LICENSE\n", "AGPL text", "MIT text", "Go: LICENSE", "example.test/dep: LICENSE", "Dep license",
		"@scope/pkg-b: LICENSE.md\npkg-a: LICENSE\n", "@scope/pkg-b: NOTICE", "B notice", "tailwindcss: LICENSE",
		"@fontsource/jetbrains-mono: LICENSE\n@fontsource/manrope: LICENSE\n", "tw-animate-css: LICENSE",
	} {
		if !strings.Contains(hub, text) {
			t.Errorf("hub file lacks %q", text)
		}
	}
	if strings.Count(hub, "Shared MIT text") != 1 || strings.Count(hub, "OFL text") != 1 {
		t.Error("a text shared by several files is not printed once")
	}
	if strings.Contains(hub, "1.0.0") || strings.Contains(hub, "2.0.0") || strings.Contains(hub, "package dep") {
		t.Error("hub file names a version or holds a code file")
	}
	again, hubAgain, err := generate(root, true)
	if err != nil || again != agent || hubAgain != hub {
		t.Fatalf("a second run gives other bytes (%v)", err)
	}

	for _, missing := range []struct{ file, name string }{
		{"dep/LICENSE", "example.test/dep"},
		{"web/node_modules/pkg-a/LICENSE", "pkg-a"},
		{"web/node_modules/tw-animate-css/LICENSE", "tw-animate-css"},
		{inventory, inventory},
	} {
		root := fakeRepo(t)
		if err := os.Remove(filepath.Join(root, missing.file)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := generate(root, true); err == nil || !strings.Contains(err.Error(), missing.name) {
			t.Errorf("without %s: %v, want an error naming %s", missing.file, err, missing.name)
		}
	}
}

func TestS8_LIC_4_CheckNamesStaleFiles(t *testing.T) {
	root := fakeRepo(t)
	if err := write(root); err != nil {
		t.Fatal(err)
	}
	copyFile(t, filepath.Join(root, hubFile), filepath.Join(root, builtFile))
	if stale, err := check(root); err != nil || len(stale) > 0 {
		t.Fatalf("fresh files: %v %v", stale, err)
	}
	writeFile(t, filepath.Join(root, "dep/LICENSE"), "Changed dep license")
	writeFile(t, filepath.Join(root, agentFile), "stale")
	writeFile(t, filepath.Join(root, builtFile), "old build")
	stale, err := check(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{agentFile, hubFile, builtFile}; !slices.Equal(stale, want) {
		t.Fatalf("stale %v, want %v", stale, want)
	}
}

// fakeRepo builds a module shaped like the repository: its own licenses, an agent that links only the standard
// library, a hub that links a replaced module, and a built SPA whose packages sit in a pnpm node_modules.
func fakeRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                              "module example.test/repo\n\ngo 1.22\n\nrequire example.test/dep v0.0.0\n\nreplace example.test/dep => ./dep\n",
		"LICENSE":                             "AGPL text\n",
		"cmd/agent/LICENSE":                   "MIT text\n",
		"cmd/agent/main.go":                   "package main\n\nfunc main() {}\n",
		"cmd/hub/main.go":                     "package main\n\nimport \"example.test/dep\"\n\nfunc main() { dep.F() }\n",
		"dep/go.mod":                          "module example.test/dep\n\ngo 1.22\n",
		"dep/dep.go":                          "package dep\n\nfunc F() {}\n",
		"dep/licenses.go":                     "package dep\n",
		"dep/LICENSE":                         "Dep license\r\n",
		"web/static/robots.txt":               "",
		inventory:                             `[{"name":"@scope/pkg-b","version":"2.0.0"},{"name":"pkg-a","version":"1.0.0"}]`,
		"web/node_modules/pkg-a/package.json": `{"name":"pkg-a","version":"1.0.0"}`,
		"web/node_modules/pkg-a/LICENSE":      "Shared MIT text\n",
		"web/node_modules/.pnpm/@scope+pkg-b@2.0.0_peer@1.0.0/node_modules/@scope/pkg-b/LICENSE.md": "Shared MIT text\n",
		"web/node_modules/.pnpm/@scope+pkg-b@2.0.0_peer@1.0.0/node_modules/@scope/pkg-b/NOTICE":     "B notice\n",
		"web/node_modules/.pnpm/@scope+pkg-b@2.0.01/node_modules/@scope/pkg-b/LICENSE":              "Wrong version\n",
		"web/node_modules/tailwindcss/LICENSE":                                                      "Tailwind text\n",
		"web/node_modules/tw-animate-css/LICENSE":                                                   "Animate text\n",
		"web/node_modules/@fontsource/manrope/LICENSE":                                              "OFL text\n",
		"web/node_modules/@fontsource/jetbrains-mono/LICENSE":                                       "OFL text\n",
	}
	for name, text := range files {
		writeFile(t, filepath.Join(root, name), text)
	}
	return root
}

func writeFile(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, to, string(data))
}

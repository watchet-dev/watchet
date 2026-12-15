// Command notices writes the license notices that ship with the agent and the hub (docs/spec/impl/stage-8).
//
//	go run ./tools/notices         after `make web`: writes cmd/agent/licenses.txt and web/static/licenses.txt
//	go run ./tools/notices -check  names each of those files, and web/build/licenses.txt, that a run would change
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/release"
)

const (
	agentFile = "cmd/agent/licenses.txt"
	hubFile   = "web/static/licenses.txt"
	builtFile = "web/build/licenses.txt"
	// inventory is written by Vite's build.license (web/vite.config.ts); SvelteKit does not copy .vite into web/build.
	inventory = "web/.svelte-kit/output/client/.vite/licenses.json"
)

type target struct{ goos, goarch, goarm string }

var (
	agentTargets = []target{{"linux", "amd64", ""}, {"linux", "arm64", ""}, {"linux", "arm", "7"}}
	hubTargets   = []target{{"linux", "amd64", ""}, {"linux", "arm64", ""}}
	// webExtras ship in the SPA but are missing from Vite's inventory, which lists only JavaScript modules:
	// stylesheets imported from CSS and fonts.
	webExtras = []string{"tailwindcss", "tw-animate-css", "@fontsource/manrope", "@fontsource/jetbrains-mono"}
	// codeExtensions keep source files named like licenses (licenses.go) out of the notices.
	codeExtensions = []string{".go", ".js", ".mjs", ".cjs", ".ts", ".json", ".svelte", ".css", ".map"}
)

const rule = "================================================================================"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	switch {
	case len(args) == 0:
		return write(".")
	case len(args) == 1 && args[0] == "-check":
		stale, err := check(".")
		if err != nil {
			return err
		}
		for _, name := range stale {
			fmt.Fprintln(out, name+" is out of date: run `make web && go run ./tools/notices`")
		}
		if len(stale) > 0 {
			return errors.New("license notices are out of date")
		}
		return nil
	}
	return errors.New("usage: go run ./tools/notices [-check]")
}

func write(root string) error {
	agent, hub, err := generate(root, true)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, agentFile), []byte(agent), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, hubFile), []byte(hub), 0o600)
}

// check returns the committed files, and the copy in the SPA build, that differ from a regeneration.
func check(root string) ([]string, error) {
	agent, hub, err := generate(root, true)
	if err != nil {
		return nil, err
	}
	var stale []string
	for _, f := range []struct{ name, want string }{{agentFile, agent}, {hubFile, hub}, {builtFile, hub}} {
		got, err := os.ReadFile(filepath.Join(root, f.name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if string(got) != f.want {
			stale = append(stale, f.name)
		}
	}
	return stale, nil
}

// generate returns the agent and hub files of the repository at root. Without web the hub file stops after its Go
// part, which is a prefix of the full file.
func generate(root string, web bool) (agent, hub string, err error) {
	agentPart, err := goPart(root, "./cmd/agent", agentTargets)
	if err != nil {
		return "", "", err
	}
	hubPart, err := goPart(root, "./cmd/hub", hubTargets)
	if err != nil {
		return "", "", err
	}
	own, err := ownTexts(root)
	if err != nil {
		return "", "", err
	}
	agent = "# Licenses of the Watchet agent\n\nThe Watchet agent is licensed under the MIT license below. It is " +
		"built with Go and the Go modules listed\nafter it, each under its own license. Source code: " + release.Repository + "\n" +
		sections(own[1:]) + "\n\n## Go and Go modules\n" + sections(agentPart)
	hub = "# Licenses of the Watchet hub\n\nThe Watchet hub is licensed under the GNU Affero General Public License " +
		"v3.0 only, except the packages it\nshares with the agent (cmd/agent, internal/agent, internal/proto, " +
		"internal/clock, internal/redact and\ninternal/version), which are licensed under the MIT license. Both " +
		"texts follow, then the licenses of the\nsoftware the hub contains: Go and Go modules, then the web " +
		"interface. Source code:\n" + release.Repository + "\n" + sections(own) + "\n\n## Go and Go modules\n" + sections(hubPart)
	if web {
		part, err := webPart(root)
		if err != nil {
			return "", "", err
		}
		hub += "\n\n## Web interface\n" + sections(part)
	}
	return agent, hub, nil
}

// notice is one license text and every file that carries it, as "<software>: <file>".
type notice struct {
	names []string
	text  string
}

func sections(notices []notice) string {
	var b strings.Builder
	for _, n := range notices {
		b.WriteString("\n" + rule + "\n" + strings.Join(n.names, "\n") + "\n" + rule + "\n\n" + n.text + "\n")
	}
	return b.String()
}

// ownTexts returns the Watchet AGPL license, then the MIT license of the agent and the packages it is built from.
func ownTexts(root string) ([]notice, error) {
	var own []notice
	for _, name := range []string{"LICENSE", "cmd/agent/LICENSE"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return nil, err
		}
		own = append(own, notice{names: []string{"Watchet: " + name}, text: normalize(data)})
	}
	return own, nil
}

// software is a piece of software in a build and the directory holding its license files.
type software struct{ name, dir string }

// goPart returns the license notices of Go and of every module that pkg links for the targets.
func goPart(root, pkg string, targets []target) ([]notice, error) {
	goroot, err := goCommand(root, nil, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	found := map[string]software{"Go": {"Go", strings.TrimSpace(string(goroot))}}
	for _, t := range targets {
		env := []string{"GOOS=" + t.goos, "GOARCH=" + t.goarch, "CGO_ENABLED=0"}
		if t.goarm != "" {
			env = append(env, "GOARM="+t.goarm)
		}
		out, err := goCommand(root, env, "list", "-deps", "-json=Module", pkg)
		if err != nil {
			return nil, err
		}
		for dec := json.NewDecoder(bytes.NewReader(out)); ; {
			var p struct{ Module *goModule }
			if err := dec.Decode(&p); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, err
			}
			if m := p.Module; m != nil && !m.Main {
				dir := m.Dir
				if m.Replace != nil {
					dir = m.Replace.Dir
				}
				found[m.Path] = software{m.Path, dir}
			}
		}
	}
	return collect(slices.Collect(maps.Values(found)))
}

type goModule struct {
	Path, Dir string
	Main      bool
	Replace   *goModule
}

func goCommand(root string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// webPart returns the license notices of the npm packages in the SPA build.
func webPart(root string) ([]notice, error) {
	modules := filepath.Join(root, "web", "node_modules")
	data, err := os.ReadFile(filepath.Join(root, inventory))
	if err != nil {
		return nil, fmt.Errorf("%s: %w (run make web first)", inventory, err)
	}
	var packages []struct{ Name, Version string }
	if err := json.Unmarshal(data, &packages); err != nil {
		return nil, fmt.Errorf("%s: %w", inventory, err)
	}
	var found []software
	for _, p := range packages {
		dir, err := packageDir(modules, p.Name, p.Version)
		if err != nil {
			return nil, err
		}
		found = append(found, software{p.Name, dir})
	}
	for _, name := range webExtras {
		found = append(found, software{name, filepath.Join(modules, filepath.FromSlash(name))})
	}
	return collect(found)
}

// packageDir finds a package of the inventory: a direct dependency in node_modules, else its copy in pnpm's store.
func packageDir(modules, name, version string) (string, error) {
	dir := filepath.Join(modules, filepath.FromSlash(name))
	var manifest struct{ Version string }
	if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(data, &manifest) == nil && manifest.Version == version {
		return dir, nil
	}
	entries, err := os.ReadDir(filepath.Join(modules, ".pnpm"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	prefix := strings.ReplaceAll(name, "/", "+") + "@" + version
	for _, e := range entries {
		if rest, ok := strings.CutPrefix(e.Name(), prefix); ok && (rest == "" || rest[0] == '_' || rest[0] == '(') {
			return filepath.Join(modules, ".pnpm", e.Name(), "node_modules", filepath.FromSlash(name)), nil
		}
	}
	return "", fmt.Errorf("%s@%s: not found in web/node_modules", name, version)
}

// collect reads the license files of each piece of software and prints a text shared by several files once.
func collect(found []software) ([]notice, error) {
	names := map[string][]string{}
	for _, s := range found {
		entries, err := os.ReadDir(s.dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.name, err)
		}
		count := 0
		for _, e := range entries {
			if e.IsDir() || !isLicense(e.Name()) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", s.name, err)
			}
			text := normalize(data)
			names[text] = append(names[text], s.name+": "+e.Name())
			count++
		}
		if count == 0 {
			return nil, fmt.Errorf("%s: no license file in %s", s.name, s.dir)
		}
	}
	notices := make([]notice, 0, len(names))
	for text, n := range names {
		slices.Sort(n)
		notices = append(notices, notice{names: n, text: text})
	}
	slices.SortFunc(notices, func(a, b notice) int { return strings.Compare(a.names[0], b.names[0]) })
	return notices, nil
}

func isLicense(name string) bool {
	lower := strings.ToLower(name)
	if slices.Contains(codeExtensions, path.Ext(lower)) {
		return false
	}
	return strings.Contains(lower, "licen") || strings.HasPrefix(lower, "copying") ||
		strings.HasPrefix(lower, "notice") || strings.HasPrefix(lower, "patents")
}

func normalize(data []byte) string {
	return strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
}

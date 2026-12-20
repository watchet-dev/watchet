// Command release writes the files of a GitHub release and prints its notes (docs/spec/impl/stage-8).
//
//	go run ./tools/release assets <version> <dir>  renders install-agent.sh, install-hub.sh and SHA256SUMS next to the
//	                                               agents in dir
//	go run ./tools/release notes <version>         prints the CHANGELOG.md section of the version
package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/installer"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 3 && args[0] == "assets":
		return assets(args[1], args[2])
	case len(args) == 2 && args[0] == "notes":
		changelog, err := os.ReadFile("CHANGELOG.md")
		if err != nil {
			return err
		}
		text, err := notes(changelog, args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Print(text)
		return err
	}
	return errors.New("usage: release assets <version> <dir> | release notes <version>")
}

// assets renders install-agent.sh for the agents in dir and install-hub.sh, and writes SHA256SUMS for all five files.
func assets(version, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	sums := map[string]string{}
	for _, arch := range []string{"amd64", "arm64", "armv7"} {
		name := "watchet-agent-" + arch
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		sums[name] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	script, err := installer.Render(release.Repository, version, installer.Checksums{
		AMD64: sums["watchet-agent-amd64"], ARM64: sums["watchet-agent-arm64"], ARMv7: sums["watchet-agent-armv7"],
	})
	if err != nil {
		return err
	}
	if err := root.WriteFile("install-agent.sh", script, 0o600); err != nil {
		return err
	}
	sums["install-agent.sh"] = fmt.Sprintf("%x", sha256.Sum256(script))
	hub, err := installer.RenderHub(release.Repository, installer.HubImage, version)
	if err != nil {
		return err
	}
	if err := root.WriteFile("install-hub.sh", hub, 0o600); err != nil {
		return err
	}
	sums["install-hub.sh"] = fmt.Sprintf("%x", sha256.Sum256(hub))
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(sums)) {
		fmt.Fprintf(&out, "%s  %s\n", sums[name], name)
	}
	return root.WriteFile("SHA256SUMS", []byte(out.String()), 0o600)
}

// notes returns the body of the "## v<version>" section, without its heading and surrounding blank lines.
func notes(changelog []byte, version string) (string, error) {
	var body []string
	found := false
	for line := range strings.Lines(string(changelog)) {
		heading := strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(heading, "## ") {
			if found {
				break
			}
			found = heading == "## v"+version
			continue
		}
		if found {
			body = append(body, line)
		}
	}
	text := strings.Trim(strings.Join(body, ""), "\n")
	if text == "" {
		return "", fmt.Errorf("CHANGELOG.md has no notes for v%s", version)
	}
	return text + "\n", nil
}

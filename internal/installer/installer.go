// Package installer renders the install scripts each release publishes: install-agent.sh next to its agents and
// install-hub.sh for the hub.
package installer

import (
	"bytes"
	_ "embed"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/template"

	"github.com/watchet-dev/watchet/internal/proto"
)

//go:embed install-agent.sh.tmpl
var installTemplate string

var (
	installScript  = template.Must(template.New("install-agent").Parse(installTemplate))
	installVersion = regexp.MustCompile("^[0-9A-Za-z.+-]+$")
	installHost    = regexp.MustCompile("^[0-9A-Za-z._-]+$")
	basePath       = regexp.MustCompile("^(/[0-9A-Za-z._-]+)*$")
	sha256Pattern  = regexp.MustCompile("^[0-9a-fA-F]{64}$")
)

// Checksums holds the SHA-256 of each agent binary of the release.
type Checksums struct {
	AMD64, ARM64, ARMv7 string
}

// Render renders the install script of one release. base is the repository that publishes it
// (release.Repository); tests pass a local http server instead.
func Render(base, version string, sums Checksums) ([]byte, error) {
	if !validBase(base) {
		return nil, errors.New("invalid release repository for agent installer")
	}
	if !installVersion.MatchString(version) {
		return nil, errors.New("invalid version for agent installer")
	}
	for _, sum := range []string{sums.AMD64, sums.ARM64, sums.ARMv7} {
		if !sha256Pattern.MatchString(sum) {
			return nil, errors.New("invalid checksum for agent installer")
		}
	}
	sums = Checksums{strings.ToLower(sums.AMD64), strings.ToLower(sums.ARM64), strings.ToLower(sums.ARMv7)}
	var out bytes.Buffer
	if err := installScript.Execute(&out, struct {
		Base, Version string
		Sums          Checksums
		ResticVersion string
		ResticSums    map[string]string
	}{base, version, sums, ResticVersion, ResticSHA256}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// validBase accepts an origin as ValidOrigin does, followed by a plain path.
func validBase(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || !basePath.MatchString(parsed.Path) {
		return false
	}
	return ValidOrigin(strings.TrimSuffix(raw, parsed.Path))
}

// ValidOrigin reports whether raw is safe to use in the install script and command, single-quoted and unescaped,
// and accepted by the script (S8-INS-2). The scheme must be lowercase: the script compares it literally to pick
// its curl protocols. Forms a normalized machine URL never has are refused, so the script need not know them: an
// uppercase host, an IPv6 address with an embedded or mapped IPv4 address, a port with a leading zero.
func ValidOrigin(raw string) bool {
	origin, err := url.Parse(raw)
	if err != nil || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery ||
		strings.ContainsAny(raw, "#%") || !strings.HasPrefix(raw, origin.Scheme+"://") || origin.Scheme != "https" && (origin.Scheme != "http" || !proto.PlainAllowed(origin)) {
		return false
	}
	host, port := origin.Hostname(), origin.Port()
	if host != strings.ToLower(host) {
		return false
	}
	if strings.HasPrefix(origin.Host, "[") {
		if ip, err := netip.ParseAddr(host); err != nil || !ip.Is6() || ip.Is4In6() || strings.Contains(host, ".") {
			return false
		}
	} else if !installHost.MatchString(host) {
		return false
	}
	if port == "" {
		return !strings.HasSuffix(origin.Host, ":")
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535 && port[0] != '0'
}

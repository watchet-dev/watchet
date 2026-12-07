package agentdist

import (
	"bytes"
	_ "embed"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/template"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/proto"
)

//go:embed install-agent.sh.tmpl
var installTemplate string

var (
	installScript  = template.Must(template.New("install-agent").Parse(installTemplate))
	installVersion = regexp.MustCompile("^[0-9A-Za-z.+-]+$")
	installHost    = regexp.MustCompile("^[0-9A-Za-z._-]+$")
	sha256Pattern  = regexp.MustCompile("^[0-9a-fA-F]{64}$")
)

type Checksums struct {
	AMD64, ARM64, ARMv7 string
}

func RenderInstall(origin, version string, sums Checksums) ([]byte, error) {
	if !ValidInstallOrigin(origin) {
		return nil, errors.New("invalid machine URL for agent installer")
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
		Origin, Version string
		Sums            Checksums
		ResticVersion   string
		ResticSums      map[string]string
	}{origin, version, sums, ResticVersion, ResticSHA256}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ValidInstallOrigin reports whether raw is safe to use in the install script and command.
// The scheme must be lowercase: the script compares it literally to pick its proxy settings.
func ValidInstallOrigin(raw string) bool {
	origin, err := url.Parse(raw)
	if err != nil || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery ||
		strings.ContainsAny(raw, "#%") || !strings.HasPrefix(raw, origin.Scheme+"://") || origin.Scheme != "https" && (origin.Scheme != "http" || !proto.PlainAllowed(origin)) {
		return false
	}
	host, port := origin.Hostname(), origin.Port()
	if strings.HasPrefix(origin.Host, "[") {
		if ip := net.ParseIP(host); ip == nil || !strings.Contains(host, ":") {
			return false
		}
	} else if !installHost.MatchString(host) {
		return false
	}
	if port == "" {
		return !strings.HasSuffix(origin.Host, ":")
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}

func serveInstall(origin func() string, version string, sums Checksums) httpx.Handler {
	return func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Cache-Control", "no-store")
		script, err := RenderInstall(origin(), version, sums)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		_, err = w.Write(script)
		return err
	}
}

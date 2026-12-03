// Package config validates agent connection settings.
package config

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/proto"
)

const DefaultDataDir = "/var/lib/watchet-agent"

type Config struct {
	Socket, Token, DataDir, CAFile string
}

var tokenPattern = regexp.MustCompile("^wta_[A-Za-z0-9_-]{43}$")

func ValidToken(s string) bool { return tokenPattern.MatchString(s) }

func Origin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" ||
		strings.Contains(raw, "#") || (u.EscapedPath() != "" && u.EscapedPath() != "/") ||
		(u.Scheme != "https" && (u.Scheme != "http" || !proto.PlainAllowed(u))) {
		return nil, errors.New("invalid WATCHET_HUB_URL")
	}
	if port := u.Port(); port != "" || strings.HasSuffix(u.Host, ":") {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("invalid WATCHET_HUB_URL port")
		}
	}
	if host := u.Hostname(); strings.HasPrefix(u.Host, "[") || strings.Contains(host, ":") {
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.Is6() || ip.Zone() != "" {
			return nil, errors.New("invalid WATCHET_HUB_URL host")
		}
	}
	u.Path, u.RawPath = "", ""
	return u, nil
}

func Parse(args []string, getenv func(string) string) (Config, error) {
	var c Config
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&c.Socket, "hub-url", getenv("WATCHET_HUB_URL"), "")
	flags.StringVar(&c.DataDir, "data-dir", getenv("WATCHET_AGENT_DATA_DIR"), "")
	flags.StringVar(&c.CAFile, "ca-file", getenv("WATCHET_AGENT_CA_FILE"), "")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return Config{}, errors.New("invalid run arguments")
	}
	u, err := Origin(c.Socket)
	if err != nil {
		return Config{}, err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = "/api/watchet/agent/ws"
	c.Socket = u.String()
	c.Token = getenv("WATCHET_AGENT_TOKEN")
	if !ValidToken(c.Token) {
		return Config{}, errors.New("invalid WATCHET_AGENT_TOKEN")
	}
	if c.DataDir == "" {
		c.DataDir = DefaultDataDir
	}
	return c, nil
}

func (c Config) HTTPClient() (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if c.CAFile != "" {
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, errors.New("invalid WATCHET_AGENT_CA_FILE: cannot read system roots")
		}
		pem, err := os.ReadFile(c.CAFile)
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid WATCHET_AGENT_CA_FILE")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

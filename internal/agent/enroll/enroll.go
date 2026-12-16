// Package enroll exchanges a one-time code for the agent's service credentials.
package enroll

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/config"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/redact"
)

const DefaultDir = "/etc/watchet-agent"

var (
	codePattern = regexp.MustCompile("^wte_[A-Za-z0-9_-]{43}$")
	// caPath keeps the CA file path one plain agent.env value that systemd and backup setup read alike.
	caPath    = regexp.MustCompile("^/[0-9A-Za-z._/@+,-]+$")
	errorCode = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")
)

// Run enrolls through origin with code and writes dir/agent.env. caFile, when set, is trusted in addition to the
// system roots, as by run, and kept in agent.env.
func Run(ctx context.Context, origin, code, caFile, dir string) error {
	if os.Geteuid() != 0 {
		return errors.New("enroll requires root")
	}
	group, err := user.LookupGroup("watchet-agent")
	if err != nil {
		return errors.New("enroll requires the watchet-agent group")
	}
	gid, err := strconv.Atoi(group.Gid)
	if err != nil {
		return errors.New("invalid watchet-agent group")
	}
	return enroll(ctx, origin, code, caFile, dir, 0, gid)
}

func enroll(ctx context.Context, raw, code, caFile, dir string, uid, gid int) error {
	origin, err := config.Origin(raw)
	if err != nil {
		return err
	}
	if !codePattern.MatchString(code) {
		return errors.New("invalid enrollment code")
	}
	if caFile != "" {
		if caFile, err = filepath.Abs(caFile); err != nil || !caPath.MatchString(caFile) {
			return errors.New("invalid WATCHET_AGENT_CA_FILE path")
		}
	}
	hostname, _ := os.Hostname()
	// hub_url lets the hub refuse another origin before it spends the code (S1-SRV-3).
	body, err := json.Marshal(map[string]string{"code": code, "hostname": hostname, "hub_url": origin.String()})
	if err != nil {
		return errors.New("cannot encode enrollment request")
	}
	ctx, cancel := clock.WithTimeout(ctx, clock.Real(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin.String()+"/api/watchet/agent/enroll", bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot create enrollment request")
	}
	req.Header.Set("Content-Type", "application/json")
	client, err := conn.HTTPClient(caFile)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("enroll: request failed")
	}
	defer resp.Body.Close()
	var data struct {
		Code   string
		HubURL string `json:"hub_url"`
		Token  string
	}
	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	valid := err == nil && len(rawBody) <= 8192 && json.Unmarshal(rawBody, &data) == nil
	if resp.StatusCode != http.StatusOK {
		if !valid || !errorCode.MatchString(data.Code) || redact.String(data.Code) != data.Code {
			return fmt.Errorf("enroll: HTTP %d", resp.StatusCode)
		}
		switch hub, err := config.Origin(data.HubURL); {
		case data.Code == "enroll_invalid":
			return fmt.Errorf("enroll: HTTP %d %s: the enrollment code was already used or has expired; "+
				"if you did not use it, rotate the server's token in the hub", resp.StatusCode, data.Code)
		case data.Code == "hub_url_mismatch" && err == nil:
			return fmt.Errorf("enroll: HTTP %d %s: this hub enrolls agents at %s; run again with --hub-url %s",
				resp.StatusCode, data.Code, hub, hub)
		}
		return fmt.Errorf("enroll: HTTP %d %s", resp.StatusCode, data.Code)
	}
	hub, err := config.Origin(data.HubURL)
	if !valid || err != nil || !sameOrigin(origin, hub) || !config.ValidToken(data.Token) {
		return errors.New("enroll: HTTP 200 invalid hub response")
	}
	if err := writeEnv(dir, hub.String(), data.Token, caFile, uid, gid); err != nil {
		return fmt.Errorf("write agent.env: %w", err)
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func writeEnv(dir, origin, token, caFile string, uid, gid int) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".agent-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	content := fmt.Sprintf("WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", origin, token)
	if caFile != "" {
		content += "WATCHET_AGENT_CA_FILE=" + caFile + "\n"
	}
	if _, err := io.WriteString(f, content); err != nil {
		return err
	}
	if err := f.Chown(uid, gid); err != nil {
		return err
	}
	if err := f.Chmod(0o640); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, "agent.env")); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

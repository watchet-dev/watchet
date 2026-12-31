package sites

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/redact"
)

type siteMeta struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	Host string `json:"host,omitempty"`
	Port *int   `json:"port,omitempty"`
	DNS  string `json:"dns_type,omitempty"`
}

// HostLookup is the resolution of the TCP or ping host or the DNS server a write names, made before its transaction (S11-VAL-4).
type HostLookup struct {
	host  string
	addrs []netip.Addr
}

// LookupHost resolves the target host named in a write, at most 5 s, before the write transaction opens. A name that
// does not resolve gives no addresses: it is saved, and its checks then fail with a DNS error.
func (s *Service) LookupHost(ctx context.Context, input Fields) HostLookup {
	host, code := targetHost(input)
	if _, err := netip.ParseAddr(host); code != "" || err == nil {
		return HostLookup{}
	}
	ctx, cancel := clock.WithTimeout(ctx, s.clock, 5*time.Second)
	defer cancel()
	resolved, err := s.egress.LookupHost(ctx, host)
	if err != nil {
		return HostLookup{host: host}
	}
	lookup := HostLookup{host: host, addrs: make([]netip.Addr, 0, len(resolved))}
	for _, ip := range resolved {
		lookup.addrs = append(lookup.addrs, ip.Unmap().WithZone(""))
	}
	return lookup
}

// targetHost is the host a write makes the hub connect to: a TCP or ping host, or the server of a DNS check, whose
// own name is only asked about.
func targetHost(input Fields) (string, string) {
	var text, kind string
	if input["dns_server"] != nil {
		if json.Unmarshal(input["dns_server"], &text) != nil {
			return "", "invalid"
		}
		server, code := dnsServer(text)
		if server == "" {
			return "", "invalid"
		}
		return serverHost(server), code
	}
	if input["type"] != nil && json.Unmarshal(input["type"], &kind) == nil && kind == typeDNS ||
		input["host"] == nil || json.Unmarshal(input["host"], &text) != nil {
		return "", "invalid"
	}
	return rawHost(text)
}

// auditSite names a site in the audit log by its redacted URL or its host, port and record type.
func auditSite(site Site) siteMeta {
	if site.Type != typeHTTP {
		return siteMeta{Name: site.Name, Host: site.Host, Port: site.Port, DNS: site.DNSType}
	}
	u, _ := url.Parse(site.URL)
	return siteMeta{Name: site.Name, URL: redact.URL(u)}
}

type fieldsMeta struct {
	Fields []string `json:"fields"`
}

type targetMeta struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type enabledChange struct {
	From bool `json:"from"`
	To   bool `json:"to"`
}

type targetPatchMeta struct {
	fieldsMeta
	Enabled *enabledChange `json:"enabled,omitempty"`
}

// CreateSite validates and stores a monitor, its initial state, SSL link and audit. A repeated request returns the
// site it already made (S0-HTTP-20).
func (s *Service) CreateSite(ctx context.Context, tx *db.Tx, limits *quota.Service, ws, actor string, input Fields, lookup HostLookup) (Site, error) {
	rid, err := httpx.TakeRID(input)
	if err != nil {
		return Site{}, err
	}
	if rid != nil {
		if first, err := siteByRID(ctx, tx, ws, *rid); !errors.Is(err, db.ErrNotFound) {
			return first, err
		}
	}
	site, headers, _, err := s.checkSiteFields(ctx, tx, ws, input, lookup, Site{}, true)
	if err != nil {
		return Site{}, err
	}
	count, err := countSites(ctx, tx, ws)
	if err != nil {
		return Site{}, err
	}
	if err := limits.Check(ctx, tx, ws, "sites", count); err != nil {
		return Site{}, err
	}
	site.ID, site.rid = db.NewID(s.clock), rid
	if err := s.sealSiteHeaders(&site, headers); err != nil {
		return Site{}, err
	}
	if site.bodyEnvelope, err = sealBody(s.keys, site.ID, site.Body); err != nil {
		return Site{}, err
	}
	if err := insertSite(ctx, tx, ws, site); err != nil {
		return Site{}, err
	}
	if err := s.linkSite(ctx, tx, ws, site); err != nil {
		return Site{}, err
	}
	if err := auditConfig(ctx, tx, ws, actor, "site.create", "site", site.ID, auditSite(site)); err != nil {
		return Site{}, err
	}
	return s.configuredSite(ctx, tx, ws, site.ID, false)
}

// targetChanged reports whether a write changed what the check asks or expects, so that it runs at once.
func targetChanged(previous, site Site) bool {
	return site.URL != previous.URL || site.Host != previous.Host || !samePort(site.Port, previous.Port) ||
		site.DNSType != previous.DNSType || site.DNSMode != previous.DNSMode || site.DNSServer != previous.DNSServer ||
		!slices.Equal(site.DNSRecords, previous.DNSRecords) || !slices.Equal(site.Conditions, previous.Conditions)
}

// PatchSite applies a revision, updates SSL links and resets the consecutive counters. A new target runs a
// check at once.
func (s *Service) PatchSite(ctx context.Context, tx *db.Tx, ws, actor, id string, input Fields, lookup HostLookup) (Site, error) {
	previous, err := readSite(ctx, tx, ws, id)
	if err != nil {
		return Site{}, err
	}
	site, headers, fields, err := s.checkSiteFields(ctx, tx, ws, input, lookup, previous, false)
	if err != nil {
		return Site{}, err
	}
	if input["headers"] != nil {
		if err := s.sealSiteHeaders(&site, headers); err != nil {
			return Site{}, err
		}
	}
	if input["body"] != nil {
		if site.bodyEnvelope, err = sealBody(s.keys, site.ID, site.Body); err != nil {
			return Site{}, err
		}
	}
	relink, err := tlsAddressChanged(previous, site)
	if err != nil {
		return Site{}, err
	}
	if relink {
		if err := s.detachSite(ctx, tx, ws, previous); err != nil {
			return Site{}, err
		}
		if err := s.linkSite(ctx, tx, ws, site); err != nil {
			return Site{}, err
		}
	}
	if err := updateSite(ctx, tx, ws, site); err != nil {
		return Site{}, err
	}
	if !relink && site.CheckDomain != previous.CheckDomain && previous.SSLTargetID != nil {
		if err := s.syncDomainCheck(ctx, tx, ws, *previous.SSLTargetID); err != nil {
			return Site{}, err
		}
	}
	site.ConsecutiveFails, site.ConsecutiveSlow = 0, 0
	if err := saveState(ctx, tx, ws, id, site.State); err != nil {
		return Site{}, err
	}
	if err := auditConfig(ctx, tx, ws, actor, "site.update", "site", id, fieldsMeta{Fields: fields}); err != nil {
		return Site{}, err
	}
	return s.configuredSite(ctx, tx, ws, id, targetChanged(previous, site))
}

// PauseSite commits an idempotent pause or resume and its incident transition.
func (s *Service) PauseSite(ctx context.Context, tx *db.Tx, ws, actor, id string, pause bool) (Site, error) {
	site, err := readSite(ctx, tx, ws, id)
	if err != nil || site.Paused == pause {
		return site, err
	}
	if err := s.writer.setPaused(ctx, tx, ws, id, pause); err != nil {
		return Site{}, err
	}
	if site.SSLTargetID != nil {
		if _, err := bumpTarget(ctx, tx, ws, *site.SSLTargetID, false); err != nil {
			return Site{}, err
		}
		if err := s.queueTargetPlan(ctx, tx, ws, *site.SSLTargetID, false); err != nil {
			return Site{}, err
		}
	}
	action := "site.resume"
	if pause {
		action = "site.pause"
	}
	if err := auditConfig(ctx, tx, ws, actor, action, "site", id, siteMeta{Name: site.Name}); err != nil {
		return Site{}, err
	}
	return s.configuredSite(ctx, tx, ws, id, false)
}

// DeleteSite resolves incidents and removes the site's rows and links.
func (s *Service) DeleteSite(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	site, err := readSite(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if err := s.engine.ResolveAll(ctx, tx, "site", id, "deleted"); err != nil {
		return err
	}
	if err := s.detachSite(ctx, tx, ws, site); err != nil {
		return err
	}
	if err := deleteSite(ctx, tx, ws, id); err != nil {
		return err
	}
	queueSitePlan(ctx, s, tx, site, checkScope{rev: site.ConfigRev + 1}, false)
	return auditConfig(ctx, tx, ws, actor, "site.delete", "site", id, auditSite(site))
}

func samePort(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (s *Service) checkSiteFields(ctx context.Context, q db.Querier, ws string, input Fields, lookup HostLookup, site Site, create bool) (Site, map[string]string, []string, error) {
	private, err := quota.AllowPrivateTargets(ctx, q, ws)
	if err != nil {
		return Site{}, nil, nil, err
	}
	headers, err := s.readSiteHeaders(site)
	if err != nil {
		return Site{}, nil, nil, err
	}
	if site.Body, err = s.requestBody(site); err != nil {
		return Site{}, nil, nil, err
	}
	saved := ""
	if !create {
		saved = site.URL
	}
	site, headers, fields, err := validateSite(input, site, saved, headers, create, siteRules{
		now: s.clock.Now(), allow: s.egress.Allows, policy: egress.Policy{AllowPrivate: private}, lookup: lookup, ping: s.pingAvailable,
	})
	if err == nil && input["group_id"] != nil {
		err = groups.Require(ctx, q, ws, site.GroupID)
	}
	if err != nil {
		return Site{}, nil, nil, err
	}
	return site, headers, fields, nil
}

func (s *Service) configuredSite(ctx context.Context, tx *db.Tx, ws, id string, immediate bool) (Site, error) {
	site, err := readSite(ctx, tx, ws, id)
	if err != nil {
		return Site{}, err
	}
	workspace, err := workspaces.ByID(ctx, tx, ws)
	if err != nil {
		return Site{}, err
	}
	scope := checkScope{workspace: ws, rev: site.ConfigRev}
	if workspace.Status == workspaces.Active && !site.Paused {
		scope.interval = time.Duration(site.IntervalS) * time.Second
	}
	queueSitePlan(ctx, s, tx, site, scope, immediate)
	return site, nil
}

func queueSitePlan(ctx context.Context, s *Service, tx *db.Tx, site Site, scope checkScope, immediate bool) {
	key := schedule.Key("site:" + site.ID)
	ctx = context.WithoutCancel(ctx)
	tx.AfterCommit(func() { s.configure(ctx, key, scope, time.Time{}, immediate) })
}

func (s *Service) queueTargetPlan(ctx context.Context, tx *db.Tx, ws, id string, immediate bool) error {
	workspace, err := workspaces.ByID(ctx, tx, ws)
	if err != nil {
		return err
	}
	plans, err := workspaceTLSScopes(ctx, tx, ws, id, workspace.Status == workspaces.Active)
	if err != nil {
		return err
	}
	if len(plans) == 0 {
		return db.ErrNotFound
	}
	plan := plans[0]
	if workspace.Status == workspaces.Active && plan.scope.interval == 0 {
		if err := s.stopTarget(ctx, tx, ws, id); err != nil {
			return err
		}
	}
	ctx = context.WithoutCancel(ctx)
	tx.AfterCommit(func() { s.configure(ctx, plan.key, plan.scope, time.Time{}, immediate) })
	return nil
}

// stopTarget resolves the certificate and domain incidents of a target that is no longer checked, since nothing could
// resolve them until its checks go on, and clears its domain evaluation, so that they start anew (S2-LNK-4).
func (s *Service) stopTarget(ctx context.Context, tx *db.Tx, ws, id string) error {
	if err := s.engine.ResolveAll(ctx, tx, "ssl", id, "paused"); err != nil {
		return err
	}
	return clearDomainCheck(ctx, tx, ws, id)
}

func (s *Service) retireTargetPlan(ctx context.Context, tx *db.Tx, id string, rev int64) {
	key := schedule.Key("ssl:" + id)
	ctx = context.WithoutCancel(ctx)
	tx.AfterCommit(func() { s.configure(ctx, key, checkScope{rev: rev}, time.Time{}, false) })
}

func (s *Service) sealSiteHeaders(site *Site, headers map[string]string) error {
	if len(headers) == 0 {
		site.headerEnvelope = ""
		return nil
	}
	plain, err := json.Marshal(headers)
	if err != nil {
		return err
	}
	defer clear(plain)
	site.headerEnvelope, err = s.keys.Seal(siteTable, headerColumn, site.ID, plain)
	return err
}

func (s *Service) readSiteHeaders(site Site) (map[string]string, error) {
	if site.headerEnvelope == "" {
		return nil, nil
	}
	raw, err := s.keys.Open(siteTable, headerColumn, site.ID, site.headerEnvelope)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	var headers map[string]string
	if err := json.Unmarshal(raw, &headers); err != nil {
		return nil, errors.New("invalid encrypted header object")
	}
	return headers, nil
}

// MaskedHeaders returns only the header names and mask markers.
func (s *Service) MaskedHeaders(site Site) (map[string]string, error) {
	headers, err := s.readSiteHeaders(site)
	if headers == nil {
		headers = map[string]string{}
	}
	for name := range headers {
		headers[name] = headerMask
	}
	return headers, err
}

// tlsAddress returns the certificate target address of a site URL: its host and the URL port or 443.
func tlsAddress(raw string) (string, int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", 0, err
	}
	port := 443
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			return "", 0, err
		}
	}
	return u.Hostname(), port, nil
}

// tlsAddressChanged reports whether an edit moves the site to another certificate target (S2-LNK-2):
// check_ssl changed, or check_ssl is on and the URL's host or effective port changed.
func tlsAddressChanged(previous, site Site) (bool, error) {
	if site.CheckSSL != previous.CheckSSL {
		return true, nil
	}
	if !site.CheckSSL || site.URL == previous.URL {
		return false, nil
	}
	oldHost, oldPort, err := tlsAddress(previous.URL)
	if err != nil {
		return false, err
	}
	host, port, err := tlsAddress(site.URL)
	if err != nil {
		return false, err
	}
	return host != oldHost || port != oldPort, nil
}

func (s *Service) linkSite(ctx context.Context, tx *db.Tx, ws string, site Site) error {
	if !site.CheckSSL {
		return nil
	}
	host, port, err := tlsAddress(site.URL)
	if err != nil {
		return err
	}
	target, err := targetByAddress(ctx, tx, ws, host, port)
	created := errors.Is(err, db.ErrNotFound)
	if created {
		target = SSLTarget{ID: db.NewID(s.clock), Host: host, Port: port, Enabled: true, AutoCreated: true}
		err = insertTarget(ctx, tx, ws, target)
	}
	if err != nil {
		return err
	}
	count, err := linkCount(ctx, tx, ws, target.ID)
	if err != nil {
		return err
	}
	if count == 0 {
		workspace, err := workspaces.ByID(ctx, tx, ws)
		if err != nil {
			return err
		}
		event := sslEvent(ws, workspace.Slug, target, sslResolve(sslUnreachable, "linked"))
		if err := s.engine.Resolve(ctx, tx, event); err != nil {
			return err
		}
	}
	if err := insertLink(ctx, tx, ws, target.ID, site.ID); err != nil {
		return err
	}
	if _, err := bumpTarget(ctx, tx, ws, target.ID, count == 0); err != nil {
		return err
	}
	return s.queueTargetPlan(ctx, tx, ws, target.ID, created)
}

func (s *Service) detachSite(ctx context.Context, tx *db.Tx, ws string, site Site) error {
	if site.SSLTargetID == nil {
		return nil
	}
	target, err := readTarget(ctx, tx, ws, *site.SSLTargetID)
	if err != nil {
		return err
	}
	count, err := linkCount(ctx, tx, ws, target.ID)
	if err != nil {
		return err
	}
	if target.AutoCreated && count == 1 {
		if err := s.engine.ResolveAll(ctx, tx, "ssl", target.ID, "deleted"); err != nil {
			return err
		}
		s.retireTargetPlan(ctx, tx, target.ID, target.Rev+1)
		return deleteTarget(ctx, tx, ws, target.ID)
	}
	if err := unlinkSite(ctx, tx, ws, target.ID, site.ID); err != nil {
		return err
	}
	if _, err := bumpTarget(ctx, tx, ws, target.ID, false); err != nil {
		return err
	}
	if err := s.syncDomainCheck(ctx, tx, ws, target.ID); err != nil {
		return err
	}
	return s.queueTargetPlan(ctx, tx, ws, target.ID, false)
}

// CreateTarget stores a standalone TLS target after enforcing the workspace quota.
func (s *Service) CreateTarget(ctx context.Context, tx *db.Tx, limits *quota.Service, ws, actor string, input Fields) (SSLTarget, error) {
	private, err := quota.AllowPrivateTargets(ctx, tx, ws)
	if err != nil {
		return SSLTarget{}, err
	}
	cfg, err := settings.Get(ctx, tx)
	if err != nil {
		return SSLTarget{}, err
	}
	target, _, err := validateTarget(input, SSLTarget{}, true, tx.Now(), cfg.SSLCritD, s.egress.Allows, egress.Policy{AllowPrivate: private})
	if err == nil {
		err = groups.Require(ctx, tx, ws, target.GroupID)
	}
	if err != nil {
		return SSLTarget{}, err
	}
	if _, err := targetByAddress(ctx, tx, ws, target.Host, target.Port); err == nil {
		return SSLTarget{}, &httpx.Error{Status: http.StatusConflict, Code: "ssl_target_exists", Message: "certificate target already exists"}
	} else if !errors.Is(err, db.ErrNotFound) {
		return SSLTarget{}, err
	}
	count, err := countUserTargets(ctx, tx, ws)
	if err != nil {
		return SSLTarget{}, err
	}
	if err := limits.Check(ctx, tx, ws, "ssl_targets", count); err != nil {
		return SSLTarget{}, err
	}
	target.ID = db.NewID(s.clock)
	if err := insertTarget(ctx, tx, ws, target); err != nil {
		return SSLTarget{}, err
	}
	if target.WarnDays != nil {
		if err := s.setWarnDays(ctx, tx, ws, target); err != nil {
			return SSLTarget{}, err
		}
	}
	if err := auditConfig(ctx, tx, ws, actor, "ssl.create", "ssl", target.ID, targetMeta{Host: target.Host, Port: target.Port}); err != nil {
		return SSLTarget{}, err
	}
	if err := s.queueTargetPlan(ctx, tx, ws, target.ID, true); err != nil {
		return SSLTarget{}, err
	}
	return readTarget(ctx, tx, ws, target.ID)
}

// PatchTarget changes target settings and resolves open incidents when disabling it.
func (s *Service) PatchTarget(ctx context.Context, tx *db.Tx, ws, actor, id string, input Fields) (SSLTarget, error) {
	previous, err := readTarget(ctx, tx, ws, id)
	if err != nil {
		return SSLTarget{}, err
	}
	cfg, err := settings.Get(ctx, tx)
	if err != nil {
		return SSLTarget{}, err
	}
	target, names, err := validateTarget(input, previous, false, tx.Now(), cfg.SSLCritD, s.egress.Allows, egress.Policy{})
	if err == nil && input["group_id"] != nil {
		err = groups.Require(ctx, tx, ws, target.GroupID)
	}
	if err != nil {
		return SSLTarget{}, err
	}
	if input["enabled"] != nil && !target.Enabled {
		if err := s.engine.ResolveAll(ctx, tx, "ssl", id, "disabled"); err != nil {
			return SSLTarget{}, err
		}
		target.ConsecutiveConnFails = 0
	}
	meta := targetPatchMeta{fieldsMeta: fieldsMeta{Fields: names}}
	if previous.Enabled != target.Enabled {
		meta.Enabled = &enabledChange{From: previous.Enabled, To: target.Enabled}
	}
	if err := updateTarget(ctx, tx, ws, target); err != nil {
		return SSLTarget{}, err
	}
	warned := !samePort(previous.WarnDays, target.WarnDays)
	if warned {
		if err := s.setWarnDays(ctx, tx, ws, target); err != nil {
			return SSLTarget{}, err
		}
	}
	if err := s.syncDomainCheck(ctx, tx, ws, id); err != nil {
		return SSLTarget{}, err
	}
	if err := auditConfig(ctx, tx, ws, actor, "ssl.update", "ssl", id, meta); err != nil {
		return SSLTarget{}, err
	}
	// A changed threshold may open or close an alert, so the certificate is checked at once.
	if err := s.queueTargetPlan(ctx, tx, ws, id, warned); err != nil {
		return SSLTarget{}, err
	}
	return readTarget(ctx, tx, ws, id)
}

// setWarnDays stores the warning days of a target in its override of the ssl_expiry rule (S23-WRN-2).
func (s *Service) setWarnDays(ctx context.Context, tx *db.Tx, ws string, target SSLTarget) error {
	days := 0
	if target.WarnDays != nil {
		days = *target.WarnDays
	}
	return s.engine.SetThreshold(ctx, tx, ws, sslExpiry, target.ID, float64(days))
}

// DeleteTarget removes a standalone target and resolves its incidents.
func (s *Service) DeleteTarget(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	t, err := readTarget(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	linked, err := targetLinked(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if t.AutoCreated || linked {
		return &httpx.Error{Status: http.StatusConflict, Code: "ssl_target_linked", Message: "certificate target is linked to a site"}
	}
	if err := s.engine.ResolveAll(ctx, tx, "ssl", id, "deleted"); err != nil {
		return err
	}
	if err := deleteTarget(ctx, tx, ws, id); err != nil {
		return err
	}
	s.retireTargetPlan(ctx, tx, id, t.Rev+1)
	return auditConfig(ctx, tx, ws, actor, "ssl.delete", "ssl", id, targetMeta{Host: t.Host, Port: t.Port})
}

func auditConfig(ctx context.Context, tx *db.Tx, ws, actor, action, typ, id string, meta any) error {
	return access.Audit(ctx, tx, access.Entry{Actor: actor, Action: action, WorkspaceID: &ws, TargetType: typ, TargetID: id, Meta: meta})
}

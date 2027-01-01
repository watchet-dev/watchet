package backups

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

const (
	targetDelay     = 24 * time.Hour
	targetTable     = "backup_targets"
	targetSecretCol = "secret_key"

	targetFailedAlert = "backup_target_failed"
)

// Target is a workspace's storage target (S14-API-2). Its secret key is never part of it.
type Target struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"-"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Endpoint    string `json:"endpoint"`
	Region      string `json:"region"`
	Bucket      string `json:"bucket"`
	Prefix      string `json:"prefix"`
	PathStyle   bool   `json:"path_style"`
	AccessKeyID string `json:"access_key_id"`
	Versioning  string `json:"versioning"`
	State       string `json:"state"`
	ProposedBy  string `json:"proposed_by"`
	// ProposedByID tells two people with one name apart (S14-API-2).
	ProposedByID string  `json:"proposed_by_id"`
	ProposedMS   int64   `json:"proposed_ms"`
	ApprovedBy   *string `json:"approved_by"`
	ApprovedMS   *int64  `json:"approved_ms"`
	EffectiveMS  *int64  `json:"effective_ms"`
	AppliedMS    *int64  `json:"applied_ms"`
	// ApplyError is the class of the last failed try to apply the change, empty when none failed (S14-TGT-12).
	ApplyError   string `json:"apply_error"`
	ApplyErrorMS *int64 `json:"apply_error_ms"`
	// The settings of an SFTP server (S19-API-1).
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	Path            string `json:"path"`
	Auth            string `json:"auth"`
	HostKey         string `json:"host_key"`
	HostFingerprint string `json:"host_fingerprint"`
	PublicKey       string `json:"public_key"`
	FreeBytes       *int64 `json:"free_bytes"`
	TotalBytes      *int64 `json:"total_bytes"`
	SpaceMS         *int64 `json:"space_ms"`
	// Error is the class of the last failed request to a current server, empty when the last one worked (S19-TGT-9).
	Error   string `json:"error"`
	ErrorMS *int64 `json:"error_ms"`
}

// PendingTarget is a pending change on the admin list (S14-API-5).
type PendingTarget struct {
	Target
	WorkspaceSlug string `json:"workspace_slug"`
	WorkspaceName string `json:"workspace_name"`
}

// WorkspaceTargets is the target route's answer: current is nil for the hub, pending nil when nothing waits.
type WorkspaceTargets struct {
	Current *Target `json:"current"`
	Pending *Target `json:"pending"`
	// HubStorage: the workspace may keep dumps in hub storage (S14-HST-1).
	HubStorage bool `json:"hub_storage"`
	// SetupServers names the servers whose repository started empty and needs "backup setup" again (S14-TGT-13).
	SetupServers []string `json:"setup_servers"`
}

// HideBucketDetails blanks where a bucket or a server is, with which key and why a change fails, for members who do not
// manage backups (S14-TGT-10, S14-TGT-12, S19-TGT-6).
func (v *WorkspaceTargets) HideBucketDetails() {
	for _, t := range []*Target{v.Current, v.Pending} {
		if t != nil {
			t.Endpoint, t.Region, t.Bucket, t.Prefix, t.AccessKeyID, t.PathStyle = "", "", "", "", "", false
			t.ApplyError, t.ApplyErrorMS = "", nil
			t.Host, t.Port, t.Username, t.Path, t.Auth = "", 0, "", "", ""
			t.HostKey, t.HostFingerprint, t.PublicKey, t.Error, t.ErrorMS = "", "", "", "", nil
		}
	}
}

// TargetInput is a proposed target (S14-API-3).
type TargetInput struct {
	Kind            string `json:"kind"`
	Name            string `json:"name"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	PathStyle       *bool  `json:"path_style"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	Path            string `json:"path"`
	Auth            string `json:"auth"`
	Password        string `json:"password"`
	HostKey         string `json:"host_key"`
	// The key pair of a sign-in with a key: the hub's own, never the caller's (S19-TGT-3).
	privateKey, publicKey string
}

// noServer reports that no field of an SFTP server is set.
func (in *TargetInput) noServer() bool {
	return in.Host == "" && in.Port == 0 && in.Username == "" && in.Path == "" && in.Auth == "" && in.Password == "" && in.HostKey == ""
}

// secret is what the hub seals of a target.
func (in *TargetInput) secret() string {
	switch {
	case in.Kind != kindSFTP:
		return in.SecretAccessKey
	case in.Auth == authKey:
		return in.privateKey
	}
	return in.Password
}

// Validate checks the rules of S14-TGT-1 and S19-TGT-1; an http endpoint is checked by the route, which knows the
// workspace.
func (in *TargetInput) Validate() httpx.FieldErrors {
	fields := httpx.FieldErrors{}
	invalid := func(field, message string) { fields[field] = httpx.FieldError{Code: "invalid", Message: message} }
	switch in.Kind {
	case "hub":
		if in.Name != "" || in.Endpoint != "" || in.Bucket != "" || in.Region != "" || in.Prefix != "" || in.AccessKeyID != "" ||
			in.SecretAccessKey != "" || in.PathStyle != nil || !in.noServer() {
			invalid("kind", "the hub target takes no settings")
		}
		return fields
	case "bucket", kindSFTP:
	default:
		invalid("kind", "expected hub, bucket or sftp")
		return fields
	}
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 60 || strings.IndexFunc(in.Name, hiddenRune) >= 0 {
		invalid("name", "expected 1 to 60 characters")
	}
	if in.Kind == kindSFTP {
		in.validateServer(invalid)
		return fields
	}
	if !in.noServer() {
		invalid("kind", "a bucket takes no server settings")
	}
	if len(in.Endpoint) > 300 || !s3.ValidEndpoint(in.Endpoint, true) {
		invalid("endpoint", "expected an https:// URL of up to 300 characters with a host and nothing else")
	}
	if in.Region == "" {
		in.Region = "us-east-1"
	}
	if !s3.ValidRegion(in.Region) {
		invalid("region", "expected 1 to 64 characters without spaces or slashes")
	}
	if !s3.ValidBucket(in.Bucket) {
		invalid("bucket", "expected a valid S3 bucket name")
	}
	if prefix, ok := s3.CleanPrefix(in.Prefix); ok {
		in.Prefix = prefix
	} else {
		invalid("prefix", "expected up to 256 printable characters, no leading / and no . or .. segment")
	}
	maps.Copy(fields, (&TargetKey{in.AccessKeyID, in.SecretAccessKey}).Validate())
	if in.PathStyle == nil {
		pathStyle := true
		in.PathStyle = &pathStyle
	}
	return fields
}

// TargetKey is a new access key for the current bucket (S14-API-8). It names nothing else, so the bucket stays the
// one a hub admin approved.
type TargetKey struct {
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

// Validate checks the key rules of S14-TGT-1.
func (in *TargetKey) Validate() httpx.FieldErrors {
	fields := httpx.FieldErrors{}
	if !s3.Printable(in.AccessKeyID, 128) {
		fields["access_key_id"] = httpx.FieldError{Code: "invalid", Message: "expected 1 to 128 printable characters"}
	}
	if !s3.Printable(in.SecretAccessKey, 256) {
		fields["secret_access_key"] = httpx.FieldError{Code: "invalid", Message: "expected 1 to 256 printable characters"}
	}
	return fields
}

func (in TargetInput) config() s3.Config {
	return s3.Config{
		Endpoint: in.Endpoint, Region: in.Region, Bucket: in.Bucket, AccessKeyID: in.AccessKeyID,
		SecretAccessKey: in.SecretAccessKey, PathStyle: in.PathStyle != nil && *in.PathStyle,
	}
}

// ProbeError is a failed probe step (S14-TGT-2).
type ProbeError struct {
	Step   string
	Status int
	Code   string
}

func (e *ProbeError) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("probe step %s failed: %s", e.Step, e.Code)
	}
	return fmt.Sprintf("probe step %s failed: HTTP %d %s", e.Step, e.Status, e.Code)
}

// targetBuckets reaches workspace buckets through their workspace's egress (S14-STO-8).
type targetBuckets struct {
	keys *secrets.Keyring
	http func(ctx context.Context, workspace string) (*http.Client, error)
}

// RegisterTargetSecrets declares the sealed secrets of workspace storage.
func RegisterTargetSecrets(keys *secrets.Keyring) error {
	if err := keys.RegisterField(sshKeyTable, sshKeyCol); err != nil {
		return err
	}
	return keys.RegisterField(targetTable, targetSecretCol)
}

// UseTargets enables workspace buckets; requests to them go through each workspace's egress client.
func (s *Storage) UseTargets(keys *secrets.Keyring, workspaceHTTP func(ctx context.Context, workspace string) (*http.Client, error)) {
	s.targets = &targetBuckets{keys: keys, http: workspaceHTTP}
}

func (s *Storage) targetClient(ctx context.Context, workspace string, cfg s3.Config) (*s3.Client, error) {
	if s.targets == nil {
		return nil, errors.New("workspace buckets are not enabled")
	}
	h, err := s.targets.http(ctx, workspace)
	if err != nil {
		return nil, err
	}
	return s3.New(cfg, h, s.clock.Now)
}

// targetObjects is a repository in a workspace's bucket, under <prefix><repository id>/ (S14-STO-1).
func (s *Storage) targetObjects(ctx context.Context, repo policyRepo) (repoObjects, error) {
	if s.targets == nil {
		return nil, errors.New("workspace buckets are not enabled")
	}
	target, sealed, err := targetWithSecret(ctx, s.db.Reader(), repo.place.target)
	if err != nil {
		return nil, err
	}
	if sealed == nil {
		return nil, forbiddenStorage
	}
	secret, err := s.targets.keys.Open(targetTable, targetSecretCol, target.ID, *sealed)
	if err != nil {
		return nil, err
	}
	in := targetInput(target, string(secret))
	client, err := s.targetClient(ctx, repo.workspace, in.config())
	if err != nil {
		return nil, err
	}
	return &bucketObjects{
		client: client, prefix: target.Prefix + repo.place.location + "/", spoolDir: s.spoolDir,
		versioned: target.Versioning == "Enabled", now: s.clock.Now,
	}, nil
}

func targetInput(t Target, secret string) TargetInput {
	pathStyle := t.PathStyle
	if t.Kind == kindSFTP {
		in := TargetInput{
			Kind: t.Kind, Host: t.Host, Port: t.Port, Username: t.Username, Path: t.Path, Auth: t.Auth, HostKey: t.HostKey,
			publicKey: t.PublicKey,
		}
		if t.Auth == authKey {
			in.privateKey = secret
		} else {
			in.Password = secret
		}
		return in
	}
	return TargetInput{
		Kind: t.Kind, Endpoint: t.Endpoint, Region: t.Region, Bucket: t.Bucket, Prefix: t.Prefix, PathStyle: &pathStyle,
		AccessKeyID: t.AccessKeyID, SecretAccessKey: secret,
	}
}

// WorkspaceTargets reads a workspace's current and pending targets.
func (s *Storage) WorkspaceTargets(ctx context.Context, q db.Querier, workspace string) (WorkspaceTargets, error) {
	var out WorkspaceTargets
	targets, err := workspaceTargets(ctx, q, workspace)
	if err != nil {
		return out, err
	}
	if out.HubStorage, err = hubStorageAllowed(ctx, q, workspace); err != nil {
		return out, err
	}
	if out.SetupServers, err = setupServers(ctx, q, workspace); err != nil {
		return out, err
	}
	for i := range targets {
		switch targets[i].State {
		case "active":
			if targets[i].Kind != "hub" {
				targets[i].Error, targets[i].ErrorMS = s.targetError(targets[i].ID)
				out.Current = &targets[i]
			}
		case "proposed", "approved":
			out.Pending = &targets[i]
		}
	}
	return out, nil
}

// CheckProposal refuses a proposal while a change is pending or to the target already current (S14-API-3).
func (s *Storage) CheckProposal(ctx context.Context, q db.Querier, workspace, kind string) error {
	targets, err := s.WorkspaceTargets(ctx, q, workspace)
	if err != nil {
		return err
	}
	if targets.Pending != nil || kind == "hub" && targets.Current == nil {
		return ErrInvalidState
	}
	if kind == "hub" && !targets.HubStorage {
		return ErrHubStorageOff
	}
	return nil
}

// probePages is enough to list the probe object, alone under its own prefix (S14-TGT-2).
const probePages = 3

// Probe is what a passed probe learned: a bucket's versioning state, or a server's disk when it tells (S19-SPC-1).
type Probe struct {
	Versioning  string
	Free, Total *int64
}

// ProbeTarget tries everything a repository needs of a workspace's storage through the workspace's egress (S14-TGT-2,
// S19-TGT-4). A failed step is a *ProbeError.
func (s *Storage) ProbeTarget(ctx context.Context, workspace string, in TargetInput) (Probe, error) {
	if in.Kind == kindSFTP {
		return s.probeServer(ctx, workspace, in)
	}
	versioning, err := s.probeBucket(ctx, workspace, in)
	return Probe{Versioning: versioning}, err
}

// probeBucket puts, reads, lists and deletes a probe object and reads versioning.
func (s *Storage) probeBucket(ctx context.Context, workspace string, in TargetInput) (string, error) {
	client, err := s.targetClient(ctx, workspace, in.config())
	if err != nil {
		return "", err
	}
	client = client.WithMaxPages(probePages)
	fail := func(step string, err error) (string, error) {
		probe := &ProbeError{Step: step, Status: s3.StatusOf(err), Code: "request_failed"}
		var known *s3.Error
		if errors.As(err, &known) && known.Code != "" {
			probe.Code = known.Code
		}
		return "", probe
	}
	key := in.Prefix + "watchet-probe-" + strings.ToLower(rand.Text())
	body := []byte("watchet probe " + key)
	sum, md5 := sha256.Sum256(body), s3.NewMD5()
	md5.Write(body)
	version, err := client.Put(ctx, key, bytes.NewReader(body), int64(len(body)), s3.PutOptions{SHA256: sum[:], MD5: md5.Sum(nil)})
	if err != nil {
		return fail("put", err)
	}
	remove := func() error {
		err := client.Delete(ctx, key, version)
		if err != nil && version != "" && (s3.Locked(err) || s3.StatusOf(err) == http.StatusNotImplemented) {
			// Locked: the bucket's default retention keeps the version until it expires; a delete marker hides it.
			// Not implemented: the store names versions without keeping them (Cloudflare R2); the key goes.
			err = client.Delete(ctx, key, "")
		}
		return err
	}
	// A failed read or list still removes the probe object, as far as the key may: the hub never cleans a
	// workspace's bucket.
	failAfterPut := func(step string, err error) (string, error) {
		_ = remove()
		return fail(step, err)
	}
	reader, _, err := client.Get(ctx, key, "", 0, -1)
	if err != nil {
		return failAfterPut("read", err)
	}
	read, err := io.ReadAll(io.LimitReader(reader, int64(len(body))+1))
	err = errors.Join(err, reader.Close())
	if err != nil || !bytes.Equal(read, body) {
		return failAfterPut("read", err)
	}
	found := false
	if err := client.List(ctx, key, func(item s3.Listed) error {
		found = found || item.Key == key
		return nil
	}); err != nil || !found {
		return failAfterPut("list", err)
	}
	versioning, step, versionErr := probeVersioning(ctx, client, key, version)
	if err := remove(); err != nil {
		return fail("delete", err)
	}
	if step != "" {
		return fail(step, versionErr)
	}
	return versioning, nil
}

// probeVersioning reads the bucket's versioning state. With versioning on it also reads the probe's version and
// finds it in a version listing, as a repository's reads pin the version they started on and its scans list
// versions. It returns the failed step and its error.
func probeVersioning(ctx context.Context, client *s3.Client, key, version string) (string, string, error) {
	versioning, err := client.Versioning(ctx)
	switch s3.StatusOf(err) {
	case http.StatusNotImplemented:
		return "", "", nil
	case http.StatusForbidden:
		// A key scoped to the bucket's objects may not read its settings: the repository works as without versioning
		// (owner, 2026-12-21).
		return "Unknown", "", nil
	}
	if err != nil {
		return "", "versioning", err
	}
	if versioning != "Enabled" {
		return versioning, "", nil
	}
	if readable, err := versionsReadable(ctx, client, key, version); err != nil || !readable {
		return "", "versions", err
	}
	return versioning, "", nil
}

func versionsReadable(ctx context.Context, client *s3.Client, key, version string) (bool, error) {
	if _, err := client.Head(ctx, key, version); err != nil {
		return false, err
	}
	found := false
	err := client.ListVersions(ctx, key, func(v s3.Version) error {
		found = found || v.Key == key
		return nil
	})
	return found && err == nil, err
}

// ProposeTargetTx stores a probed proposal, notifies and audits it (S14-TGT-2).
func (s *Service) ProposeTargetTx(ctx context.Context, tx *db.Tx, workspace string, in TargetInput, probe Probe) (Target, error) {
	if err := s.CheckProposal(ctx, tx, workspace, in.Kind); err != nil {
		return Target{}, err
	}
	user, _ := access.UserFrom(ctx)
	now := tx.Now().UnixMilli()
	target := Target{
		ID: db.NewID(s.clock), WorkspaceID: workspace, Kind: in.Kind, Name: in.Name, Endpoint: in.Endpoint, Region: in.Region,
		Bucket: in.Bucket, Prefix: in.Prefix, PathStyle: in.PathStyle != nil && *in.PathStyle, AccessKeyID: in.AccessKeyID,
		Versioning: probe.Versioning, State: "proposed", ProposedBy: user.ID, ProposedMS: now,
		Host: in.Host, Port: in.Port, Username: in.Username, Path: in.Path, Auth: in.Auth, HostKey: in.HostKey,
		PublicKey: in.publicKey, FreeBytes: probe.Free, TotalBytes: probe.Total,
	}
	if probe.Free != nil {
		target.SpaceMS = &now
	}
	var sealed *string
	if in.Kind != "hub" {
		value, err := s.targets.keys.Seal(targetTable, targetSecretCol, target.ID, []byte(in.secret()))
		if err != nil {
			return Target{}, err
		}
		sealed = &value
	}
	if err := insertTarget(ctx, tx, target, sealed); err != nil {
		return Target{}, err
	}
	ws, err := workspaceLabel(ctx, tx, workspace)
	if err != nil {
		return Target{}, err
	}
	if err := s.notifyTarget(ctx, tx, target, "backup_target_proposed",
		fmt.Sprintf("%s proposed to keep new dumps in %s", userName(ctx), targetName(target))); err != nil {
		return Target{}, err
	}
	if err := s.policy.alerts.Notify(ctx, tx, alerting.Event{
		SourceType: "hub", SourceID: "hub", SourceName: "Backup storage", Kind: "backup_target_review",
		Severity: alerting.Info, URL: "/admin/backups", At: tx.Now(),
		Reason: fmt.Sprintf("Workspace %s proposed to keep new dumps in %s", ws.name, targetPlace(target)),
	}); err != nil {
		return Target{}, err
	}
	if err := auditTarget(ctx, tx, target, "backup_target.propose", ""); err != nil {
		return Target{}, err
	}
	return readTarget(ctx, tx, target.ID)
}

// KeyChange is the workspace's current bucket and what to probe it with before its access key is replaced
// (S14-TGT-11).
func (s *Storage) KeyChange(ctx context.Context, q db.Querier, workspace string, key TargetKey) (Target, TargetInput, error) {
	targets, err := s.WorkspaceTargets(ctx, q, workspace)
	if err != nil {
		return Target{}, TargetInput{}, err
	}
	if targets.Current == nil || targets.Current.Kind != "bucket" {
		return Target{}, TargetInput{}, ErrInvalidState
	}
	probe := *targets.Current
	probe.AccessKeyID = key.AccessKeyID
	return *targets.Current, targetInput(probe, key.SecretAccessKey), nil
}

// ReplaceTargetKeyTx stores a probed access key for the bucket id, which must still be current, and for the
// workspace's earlier targets in the same place, whose frozen repositories need it too (S14-TGT-11). The hub keeps
// no client of a workspace bucket between requests, so the next one signs with the new key.
func (s *Service) ReplaceTargetKeyTx(ctx context.Context, tx *db.Tx, workspace, id string, key TargetKey, versioning string) (Target, error) {
	targets, err := s.WorkspaceTargets(ctx, tx, workspace)
	if err != nil {
		return Target{}, err
	}
	if targets.Current == nil || targets.Current.ID != id {
		return Target{}, ErrInvalidState
	}
	current := *targets.Current
	same, err := targetsAtPlace(ctx, tx, current)
	if err != nil {
		return Target{}, err
	}
	for _, target := range same {
		sealed, err := s.targets.keys.Seal(targetTable, targetSecretCol, target.ID, []byte(key.SecretAccessKey))
		if err != nil {
			return Target{}, err
		}
		if err := writeTargetKey(ctx, tx, target.ID, key.AccessKeyID, sealed, versioning); err != nil {
			return Target{}, err
		}
	}
	if err := forgetUnreadable(ctx, tx, workspace); err != nil {
		return Target{}, err
	}
	if err := s.notifyTarget(ctx, tx, current, "backup_target_key_replaced",
		fmt.Sprintf("%s replaced the access key of %s", userName(ctx), targetName(current))); err != nil {
		return Target{}, err
	}
	if err := auditTarget(ctx, tx, current, "backup_target.key", ""); err != nil {
		return Target{}, err
	}
	return readTarget(ctx, tx, id)
}

// TargetSettings reads a proposed change with its secret for the approval's probe.
func (s *Storage) TargetSettings(ctx context.Context, q db.Querier, id string) (Target, TargetInput, error) {
	target, sealed, err := targetWithSecret(ctx, q, id)
	if err != nil {
		return target, TargetInput{}, err
	}
	if target.State != "proposed" {
		return target, TargetInput{}, ErrInvalidState
	}
	secret := []byte(nil)
	if sealed != nil {
		if secret, err = s.targets.keys.Open(targetTable, targetSecretCol, id, *sealed); err != nil {
			return target, TargetInput{}, err
		}
	}
	return target, targetInput(target, string(secret)), nil
}

// ApproveTargetTx approves a proposed change, effective in 24 hours (S14-TGT-3).
func (s *Service) ApproveTargetTx(ctx context.Context, tx *db.Tx, id string, probe Probe) (Target, error) {
	proposed, err := readTarget(ctx, tx, id)
	if err != nil {
		return Target{}, err
	}
	if proposed.Kind == "hub" {
		if allowed, err := hubStorageAllowed(ctx, tx, proposed.WorkspaceID); err != nil || !allowed {
			return Target{}, cmp.Or(err, ErrHubStorageOff)
		}
	}
	if proposed.State == "proposed" {
		if stands, err := proposerStands(ctx, tx, id); err != nil || !stands {
			return Target{}, cmp.Or(err, ErrProposerLeft)
		}
	}
	user, _ := access.UserFrom(ctx)
	effective := tx.Now().Add(targetDelay).UnixMilli()
	target, err := approveTarget(ctx, tx, id, user.ID, probe.Versioning, tx.Now().UnixMilli(), effective)
	if err != nil {
		return Target{}, err
	}
	if target.Kind == kindSFTP {
		if err := writeTargetSpace(ctx, tx, id, probe.Free, probe.Total); err != nil {
			return Target{}, err
		}
	}
	if err := s.notifyTarget(ctx, tx, target, "backup_target_approved", fmt.Sprintf("%s approved keeping new dumps in %s from %s",
		userName(ctx), targetName(target), utcTokenTime(effective))); err != nil {
		return Target{}, err
	}
	if err := auditTarget(ctx, tx, target, "backup_target.approve", ""); err != nil {
		return Target{}, err
	}
	return readTarget(ctx, tx, id)
}

// CancelTargetTx cancels a pending change and forgets its secret key (S14-TGT-4). An empty workspace is a hub
// admin's cancel of any workspace's change.
func (s *Service) CancelTargetTx(ctx context.Context, tx *db.Tx, workspace, id string) (Target, error) {
	if workspace != "" {
		targets, err := s.WorkspaceTargets(ctx, tx, workspace)
		if err != nil {
			return Target{}, err
		}
		if targets.Pending == nil {
			return Target{}, ErrInvalidState
		}
		id = targets.Pending.ID
	}
	user, _ := access.UserFrom(ctx)
	target, err := cancelTarget(ctx, tx, id, user.ID, tx.Now().UnixMilli())
	if err != nil {
		return Target{}, err
	}
	if err := s.notifyTarget(ctx, tx, target, "backup_target_cancelled",
		fmt.Sprintf("%s cancelled keeping new dumps in %s", userName(ctx), targetName(target))); err != nil {
		return Target{}, err
	}
	if err := auditTarget(ctx, tx, target, "backup_target.cancel", ""); err != nil {
		return Target{}, err
	}
	return readTarget(ctx, tx, id)
}

// PendingTargets lists every workspace's pending change for hub admins (S14-API-5).
func (s *Storage) PendingTargets(ctx context.Context) ([]PendingTarget, error) {
	return pendingTargets(ctx, s.db.Reader())
}

// targetName names a target to the workspace: an own bucket by its name, not its address (S14-TGT-9).
func targetName(t Target) string {
	switch t.Kind {
	case "hub":
		return "hub storage"
	case kindSFTP:
		return fmt.Sprintf("SFTP storage %q", t.Name)
	}
	return fmt.Sprintf("bucket %q", t.Name)
}

// targetPlace names a target to hub admins, with where an own bucket is.
func targetPlace(t Target) string {
	if t.Kind == "hub" {
		return targetName(t)
	}
	if t.Kind == kindSFTP {
		return fmt.Sprintf("%s (%s, path %s)", targetName(t), net.JoinHostPort(t.Host, strconv.Itoa(t.Port)), folderOf(t.Path))
	}
	return fmt.Sprintf("%s (%s at %s)", targetName(t), t.Bucket, t.Endpoint)
}

func userName(ctx context.Context) string {
	if user, ok := access.UserFrom(ctx); ok && user.Name != "" {
		return user.Name
	}
	return "The hub"
}

// notifyTarget sends one of a workspace's target alerts to its members (S14-ALR-1).
func (s *Service) notifyTarget(ctx context.Context, tx *db.Tx, t Target, kind, reason string) error {
	ws, err := workspaceLabel(ctx, tx, t.WorkspaceID)
	if err != nil {
		return err
	}
	severity := alerting.Info
	if kind == targetFailedAlert {
		severity = alerting.Warning
	}
	return s.policy.alerts.Notify(ctx, tx, alerting.Event{
		WorkspaceID: t.WorkspaceID, SourceType: "workspace", SourceID: t.WorkspaceID, SourceName: ws.name,
		Kind: kind, Severity: severity, Reason: reason, URL: "/w/" + ws.slug + "/backups", At: tx.Now(),
	})
}

// hiddenRune is a control or format character (a tab, a right-to-left override): a name others read has none.
func hiddenRune(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// auditTarget records a target change; actor is empty for the signed-in user. The meta names the bucket but not
// its address: every member reads the workspace's audit log (S14-TGT-10), and the row keeps the address.
func auditTarget(ctx context.Context, tx *db.Tx, t Target, action, actor string) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: action, WorkspaceID: &t.WorkspaceID, TargetType: "backup_target", TargetID: t.ID,
		Meta: struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		}{t.Kind, t.Name},
	})
}

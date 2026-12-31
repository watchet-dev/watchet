package api

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

type settingsView struct {
	settings.Settings
	PublicLocked     bool   `json:"public_url_locked"`
	MachineLocked    bool   `json:"machine_url_locked"`
	EffectivePublic  string `json:"effective_public_url"`
	EffectiveMachine string `json:"effective_machine_url"`
}

func (a *Routes) view(s settings.Settings) settingsView {
	p, m := a.Options.EffectiveOrigins(s)
	return settingsView{s, a.Options.PublicLocked, a.Options.MachineLocked, p, m}
}

func (a *Routes) get(w http.ResponseWriter, r *http.Request) error {
	s, err := settings.Get(r.Context(), a.DB.Reader())
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, a.view(s))
}

type settingsPatch struct {
	PublicURL               *string `json:"public_url"`
	MachineURL              *string `json:"machine_url"`
	NetcheckTargets         *string `json:"netcheck_targets"`
	SelfBackupCron          *string `json:"self_backup_cron"`
	SelfBackupKeep          *int    `json:"self_backup_keep"`
	RetentionRawH           *int    `json:"retention_raw_h"`
	Retention1mD            *int    `json:"retention_1m_d"`
	Retention1hD            *int    `json:"retention_1h_d"`
	RetentionContainers1hD  *int    `json:"retention_containers_1h_d"`
	RetentionChecksD        *int    `json:"retention_checks_d"`
	RetentionChecks1hD      *int    `json:"retention_checks_1h_d"`
	RetentionIncidentsD     *int    `json:"retention_incidents_d"`
	RetentionNotificationsD *int    `json:"retention_notifications_d"`
	AgentMinVersion         *string `json:"agent_min_version"`
	RetentionCommandsD      *int    `json:"retention_commands_d"`
	RetentionRunsD          *int    `json:"retention_runs_d"`
	RetentionAuditD         *int    `json:"retention_audit_d"`
	SSLWarnD                *int    `json:"ssl_warn_d"`
	SSLCritD                *int    `json:"ssl_crit_d"`
	DomainWarnD             *int    `json:"domain_warn_d"`
	DomainCritD             *int    `json:"domain_crit_d"`
}

func (settingsPatch) Validate() httpx.FieldErrors { return nil }

var minVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

type change struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type settingsMeta struct {
	Fields          []string `json:"fields"`
	PublicURL       *change  `json:"public_url,omitempty"`
	MachineURL      *change  `json:"machine_url,omitempty"`
	NetcheckTargets *change  `json:"netcheck_targets,omitempty"`
	// lowered: the hub keeps less history or fewer archives than before, or makes them at other times.
	lowered bool
}

// confirmAction names the confirmation a change needs, "" for none. A request has one confirm token, so the one for
// the network check covers the addresses (S1-NET-5), and both cover a lowered limit (S0-SET-5).
func (m settingsMeta) confirmAction() string {
	switch {
	case m.NetcheckTargets != nil:
		return "settings.netcheck"
	case m.PublicURL != nil || m.MachineURL != nil:
		return "settings.urls"
	case m.lowered:
		return "settings.retention"
	}
	return ""
}

func (a *Routes) patch(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[settingsPatch](r)
	if err != nil {
		return err
	}
	if a.Options.PublicLocked && b.PublicURL != nil || a.Options.MachineLocked && b.MachineURL != nil {
		return &httpx.Error{Status: 409, Code: "url_locked", Message: "URL is locked by startup configuration"}
	}
	a.patchMu.Lock()
	defer a.patchMu.Unlock()
	ctx := r.Context()
	var view settingsView
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, "settings.update", ""); err != nil {
			return err
		}
		current, err := settings.Get(ctx, tx)
		if err != nil {
			return err
		}
		result, meta, schedule, err := a.merge(current, b)
		if err != nil {
			return err
		}
		if action := meta.confirmAction(); action != "" {
			if err := a.Access.Require(ctx, tx, action, ""); err != nil {
				return err
			}
			if err := a.Access.RequireConfirm(ctx, tx, action, "global"); err != nil {
				return err
			}
		}
		if err := settings.Save(ctx, tx, result); err != nil {
			return err
		}
		result.Updated = tx.Now().UnixMilli()
		view = a.view(result)
		tx.AfterCommit(func() {
			if meta.PublicURL != nil || meta.MachineURL != nil {
				a.Options.SetOrigins(view.EffectivePublic, view.EffectiveMachine)
			}
			if schedule != nil && current.SelfBackupCron != result.SelfBackupCron {
				if err := a.Jobs.Reschedule("selfbackup", schedule); err != nil {
					a.Options.JobError(ctx, err)
				}
			}
		})
		return access.Audit(ctx, tx, access.Entry{Action: "settings.update", TargetType: "settings", TargetID: "global", Meta: meta})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, view)
}

func (a *Routes) merge(s settings.Settings, b settingsPatch) (settings.Settings, settingsMeta, jobs.Schedule, error) {
	meta := settingsMeta{Fields: []string{}}
	fields := make(httpx.FieldErrors)
	for _, item := range []struct {
		key     string
		value   *string
		current *string
		change  **change
	}{
		{"public_url", b.PublicURL, &s.PublicURL, &meta.PublicURL},
		{"machine_url", b.MachineURL, &s.MachineURL, &meta.MachineURL},
	} {
		if item.value == nil {
			continue
		}
		v := *item.value
		if v != "" || item.key == "public_url" {
			var err error
			v, err = a.Options.Normalize(v)
			if err != nil {
				fields[item.key] = httpx.FieldError{Code: "invalid", Message: "expected a valid HTTP(S) origin"}
				continue
			}
		}
		if *item.current != v {
			*item.change = &change{From: *item.current, To: v}
			*item.current = v
			meta.Fields = append(meta.Fields, item.key)
		}
	}
	var schedule jobs.Schedule
	if b.AgentMinVersion != nil {
		v := *b.AgentMinVersion
		if len(v) > 32 || v != "" && !minVersionPattern.MatchString(v) {
			fields["agent_min_version"] = httpx.FieldError{Code: "invalid", Message: "expected MAJOR.MINOR.PATCH or an empty string"}
		} else if s.AgentMinVersion != v {
			s.AgentMinVersion = v
			meta.Fields = append(meta.Fields, "agent_min_version")
		}
	}
	if b.NetcheckTargets != nil {
		if !settings.ValidNetcheckTargets(*b.NetcheckTargets) {
			fields["netcheck_targets"] = httpx.FieldError{Code: "invalid", Message: "expected up to five host:port targets"}
		} else if s.NetcheckTargets != *b.NetcheckTargets {
			meta.NetcheckTargets = &change{From: s.NetcheckTargets, To: *b.NetcheckTargets}
			s.NetcheckTargets = *b.NetcheckTargets
			meta.Fields = append(meta.Fields, "netcheck_targets")
		}
	}
	if b.SelfBackupCron != nil {
		var err error
		schedule, err = jobs.Cron(*b.SelfBackupCron, time.UTC)
		now := a.Clock.Now()
		switch {
		case err != nil:
			fields["self_backup_cron"] = httpx.FieldError{Code: "invalid", Message: "expected a five-field cron expression"}
		case schedule.Next(now).IsZero() || schedule.Next(now).After(now.AddDate(0, 0, 366)):
			fields["self_backup_cron"] = httpx.FieldError{Code: "invalid", Message: "the expression has no run within a year"}
		}
		if s.SelfBackupCron != *b.SelfBackupCron {
			s.SelfBackupCron = *b.SelfBackupCron
			meta.lowered = true
			meta.Fields = append(meta.Fields, "self_backup_cron")
		}
	}
	for _, rule := range []struct {
		key            string
		value, current *int
		min, max       int
	}{
		{"self_backup_keep", b.SelfBackupKeep, &s.SelfBackupKeep, 1, 90},
		{"retention_raw_h", b.RetentionRawH, &s.RetentionRawH, 1, 720},
		{"retention_1m_d", b.Retention1mD, &s.Retention1mD, 1, 90},
		{"retention_1h_d", b.Retention1hD, &s.Retention1hD, 1, 3650},
		{"retention_containers_1h_d", b.RetentionContainers1hD, &s.RetentionContainers1hD, 1, 3650},
		{"retention_checks_d", b.RetentionChecksD, &s.RetentionChecksD, 1, 90},
		{"retention_checks_1h_d", b.RetentionChecks1hD, &s.RetentionChecks1hD, 1, 3650},
		{"retention_incidents_d", b.RetentionIncidentsD, &s.RetentionIncidentsD, 1, 3650},
		{"retention_notifications_d", b.RetentionNotificationsD, &s.RetentionNotificationsD, 1, 3650},
		{"retention_commands_d", b.RetentionCommandsD, &s.RetentionCommandsD, 1, 3650},
		{"retention_runs_d", b.RetentionRunsD, &s.RetentionRunsD, 1, 3650},
		{"retention_audit_d", b.RetentionAuditD, &s.RetentionAuditD, 365, 3650},
		{"ssl_warn_d", b.SSLWarnD, &s.SSLWarnD, 1, 365},
		{"ssl_crit_d", b.SSLCritD, &s.SSLCritD, 1, 365},
		{"domain_warn_d", b.DomainWarnD, &s.DomainWarnD, 1, 365},
		{"domain_crit_d", b.DomainCritD, &s.DomainCritD, 1, 365},
	} {
		if rule.value == nil {
			continue
		}
		if *rule.value < rule.min || *rule.value > rule.max {
			fields[rule.key] = httpx.FieldError{Code: "out_of_range", Message: "value is outside the supported range"}
			continue
		}
		if *rule.value != *rule.current {
			keeps := rule.key == "self_backup_keep" || strings.HasPrefix(rule.key, "retention_")
			meta.lowered = meta.lowered || keeps && *rule.value < *rule.current
			*rule.current = *rule.value
			meta.Fields = append(meta.Fields, rule.key)
		}
	}
	for _, pair := range []struct {
		warn, crit           int
		warnInput, critInput *int
		warnKey, critKey     string
	}{
		{s.SSLWarnD, s.SSLCritD, b.SSLWarnD, b.SSLCritD, "ssl_warn_d", "ssl_crit_d"},
		{s.DomainWarnD, s.DomainCritD, b.DomainWarnD, b.DomainCritD, "domain_warn_d", "domain_crit_d"},
	} {
		if pair.crit < pair.warn {
			continue
		}
		invalid := httpx.FieldError{Code: "invalid", Message: "critical threshold must be below warning threshold"}
		if pair.warnInput != nil {
			fields[pair.warnKey] = invalid
		}
		if pair.critInput != nil {
			fields[pair.critKey] = invalid
		}
	}
	if len(fields) > 0 {
		return s, meta, nil, &httpx.Error{Status: 400, Code: "validation", Message: "invalid fields", Fields: fields}
	}
	return s, meta, schedule, nil
}

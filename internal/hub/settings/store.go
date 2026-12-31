// Package settings owns the hub's singleton settings row.
package settings

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Settings contains the values stored in the global settings row.
type Settings struct {
	PublicURL               string `json:"public_url"`
	MachineURL              string `json:"machine_url"`
	NetcheckTargets         string `json:"netcheck_targets"`
	SelfBackupCron          string `json:"self_backup_cron"`
	SelfBackupKeep          int    `json:"self_backup_keep"`
	RetentionRawH           int    `json:"retention_raw_h"`
	Retention1mD            int    `json:"retention_1m_d"`
	Retention1hD            int    `json:"retention_1h_d"`
	RetentionContainers1hD  int    `json:"retention_containers_1h_d"`
	RetentionChecksD        int    `json:"retention_checks_d"`
	RetentionChecks1hD      int    `json:"retention_checks_1h_d"`
	RetentionIncidentsD     int    `json:"retention_incidents_d"`
	RetentionNotificationsD int    `json:"retention_notifications_d"`
	AgentMinVersion         string `json:"agent_min_version"`
	RetentionCommandsD      int    `json:"retention_commands_d"`
	RetentionRunsD          int    `json:"retention_runs_d"`
	RetentionAuditD         int    `json:"retention_audit_d"`
	SSLWarnD                int    `json:"ssl_warn_d"`
	SSLCritD                int    `json:"ssl_crit_d"`
	DomainWarnD             int    `json:"domain_warn_d"`
	DomainCritD             int    `json:"domain_crit_d"`
	KeyCheck                string `json:"-"`
	Created                 int64  `json:"-"`
	Updated                 int64  `json:"updated"`
}

// newestColumns is the migration that added the newest column of the settings row.
const newestColumns = 44

// Get reads the global settings row.
func Get(ctx context.Context, q db.Querier) (Settings, error) {
	s, err := get(ctx, q, newestColumns)
	if err == nil {
		return s, nil
	}
	version, versionErr := db.MigrationVersion(ctx, q)
	if versionErr == nil && version < newestColumns {
		return get(ctx, q, version)
	}
	return Settings{}, err
}

func get(ctx context.Context, q db.Querier, version int64) (Settings, error) {
	s := Settings{NetcheckTargets: "1.1.1.1:443,8.8.8.8:443,9.9.9.9:443", RetentionNotificationsD: 90, RetentionCommandsD: 30, RetentionContainers1hD: 30}
	const columns = `
		SELECT public_url, machine_url, self_backup_cron, key_check, self_backup_keep,
		       retention_raw_h, retention_1m_d, retention_1h_d, retention_checks_d, retention_checks_1h_d,
		       retention_incidents_d, retention_runs_d, retention_audit_d,
		       ssl_warn_d, ssl_crit_d, domain_warn_d, domain_crit_d, created, updated`
	query := columns
	args := []any{
		&s.PublicURL, &s.MachineURL, &s.SelfBackupCron, &s.KeyCheck, &s.SelfBackupKeep,
		&s.RetentionRawH, &s.Retention1mD, &s.Retention1hD, &s.RetentionChecksD, &s.RetentionChecks1hD,
		&s.RetentionIncidentsD, &s.RetentionRunsD, &s.RetentionAuditD,
		&s.SSLWarnD, &s.SSLCritD, &s.DomainWarnD, &s.DomainCritD, &s.Created, &s.Updated,
	}
	if version >= 5 {
		query += ", netcheck_targets, retention_notifications_d"
		args = append(args, &s.NetcheckTargets, &s.RetentionNotificationsD)
	}
	if version >= 6 {
		query += ", agent_min_version, retention_commands_d"
		args = append(args, &s.AgentMinVersion, &s.RetentionCommandsD)
	}
	if version >= 44 {
		query += ", retention_containers_1h_d"
		args = append(args, &s.RetentionContainers1hD)
	}
	err := q.QueryRowContext(ctx, query+" FROM settings WHERE id = 'global'").Scan(args...)
	return s, err
}

// Save writes the editable settings. Read and merge the row inside the same transaction.
func Save(ctx context.Context, tx *db.Tx, s Settings) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE settings
		SET public_url = ?, machine_url = ?, self_backup_cron = ?, self_backup_keep = ?,
		    retention_raw_h = ?, retention_1m_d = ?, retention_1h_d = ?,
		    retention_checks_d = ?, retention_checks_1h_d = ?, retention_incidents_d = ?,
		    retention_runs_d = ?, retention_audit_d = ?, ssl_warn_d = ?, ssl_crit_d = ?,
		    domain_warn_d = ?, domain_crit_d = ?, netcheck_targets = ?, retention_notifications_d = ?,
		    agent_min_version = ?, retention_commands_d = ?, retention_containers_1h_d = ?, updated = ?
		WHERE id = 'global'`,
		s.PublicURL, s.MachineURL, s.SelfBackupCron, s.SelfBackupKeep,
		s.RetentionRawH, s.Retention1mD, s.Retention1hD, s.RetentionChecksD, s.RetentionChecks1hD,
		s.RetentionIncidentsD, s.RetentionRunsD, s.RetentionAuditD, s.SSLWarnD, s.SSLCritD,
		s.DomainWarnD, s.DomainCritD, s.NetcheckTargets, s.RetentionNotificationsD,
		s.AgentMinVersion, s.RetentionCommandsD, s.RetentionContainers1hD, tx.Now().UnixMilli())
	return err
}

// SetKeyCheck stores the hub's encrypted key check.
func SetKeyCheck(ctx context.Context, tx *db.Tx, envelope string) error {
	_, err := tx.ExecContext(ctx, "UPDATE settings SET key_check = ?, updated = ? WHERE id = 'global'", envelope, tx.Now().UnixMilli())
	return err
}

// TelegramBot returns the sealed token and the username of the hub's own bot; both are empty without one.
func TelegramBot(ctx context.Context, q db.Querier) (token, username string, err error) {
	err = q.QueryRowContext(ctx, `SELECT telegram_bot_token, telegram_bot_username FROM settings WHERE id = 'global'`).
		Scan(&token, &username)
	return token, username, err
}

// SetTelegramBot stores the hub's own bot; empty values remove it. It leaves updated alone, which guards the
// settings form against concurrent edits.
func SetTelegramBot(ctx context.Context, tx *db.Tx, token, username string) error {
	_, err := tx.ExecContext(ctx, `UPDATE settings SET telegram_bot_token = ?, telegram_bot_username = ? WHERE id = 'global'`,
		token, username)
	return err
}

// SMTP is the hub's mail server for email channels (S15-SMTP-1); Password is its secrets envelope, "" without one.
type SMTP struct {
	Host       string
	Port       int
	Security   string // starttls or tls
	User       string
	Password   string
	From       string
	DailyLimit int // emails a day across the hub (S15-LIM-1)
}

// GetSMTP reads the SMTP settings; Host is "" while none are set.
func GetSMTP(ctx context.Context, q db.Querier) (SMTP, error) {
	var s SMTP
	err := q.QueryRowContext(ctx, `SELECT smtp_host, smtp_port, smtp_security, smtp_user, smtp_password, smtp_from,
		email_daily_limit FROM settings WHERE id = 'global'`).
		Scan(&s.Host, &s.Port, &s.Security, &s.User, &s.Password, &s.From, &s.DailyLimit)
	return s, err
}

// SetSMTP stores the SMTP settings. Like SetTelegramBot it leaves updated alone.
func SetSMTP(ctx context.Context, tx *db.Tx, s SMTP) error {
	_, err := tx.ExecContext(ctx, `UPDATE settings SET smtp_host = ?, smtp_port = ?, smtp_security = ?, smtp_user = ?,
		smtp_password = ?, smtp_from = ?, email_daily_limit = ? WHERE id = 'global'`,
		s.Host, s.Port, s.Security, s.User, s.Password, s.From, s.DailyLimit)
	return err
}

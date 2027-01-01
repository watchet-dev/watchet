// Stage 0 shared JSON types: docs/spec/impl/stage-0/03-api.md, "Shared JSON types".
// Times are unix ms; IDs are ULID strings. Each area keeps its own types in types/<area>.ts.

export type Role = 'owner' | 'developer' | 'observer';

/** Workspace permission keys (S6-PERM-1), in display order. The owner holds all; an observer none. */
export const PERMISSIONS = [
	'members.remove',
	'members.manage',
	'invites.manage',
	'servers.manage',
	'servers.commands',
	'sites.manage',
	'heartbeats.manage',
	'groups.manage',
	'maintenance.manage',
	'status.manage',
	'errors.projects',
	'errors.triage',
	'alerts.manage',
	'backups.manage',
	'backups.restore'
] as const;
export type Permission = (typeof PERMISSIONS)[number];
export type Lang = 'en' | 'ru';
export type WorkspaceStatus = 'active' | 'suspended' | 'deleted';

/** The user's sidebar menu: section ids in order and the ones under "More"; both empty is the standard one (S0-NAV-1). */
export type NavLayout = { order: string[]; hidden: string[] };

export type SelfUser = {
	id: string;
	email: string;
	name: string;
	tz: string;
	lang: Lang;
	is_admin: boolean;
	/** Two-factor sign-in is on (S18-ENR-5). */
	totp: boolean;
	nav: NavLayout;
	created: number;
};

export type WorkspaceRef = {
	id: string;
	slug: string;
	name: string;
	status: WorkspaceStatus;
	/** Members need two-factor sign-in (S18-WS-3). */
	totp_required: boolean;
};

export type Me = {
	user: SelfUser;
	memberships: { workspace: WorkspaceRef; role: Role; permissions: Permission[] }[];
	public_url: string;
	machine_url: string;
	thresholds: {
		ssl_warn_d: number;
		ssl_crit_d: number;
		domain_warn_d: number;
		domain_crit_d: number;
	};
	session: { id: string; expires_ms: number; idle_expires_ms: number };
};

export type Workspace = {
	id: string;
	slug: string;
	name: string;
	status: WorkspaceStatus;
	purge_at: number | null;
	created: number;
	role: Role | null;
	/** Admin views only. */
	owner?: { id: string; name: string; email: string };
	counts?: Record<string, number>;
};

export type Member = {
	user: { id: string; name: string; email: string };
	role: Role;
	/** Effective keys: all for the owner, none for an observer. */
	permissions: Permission[];
	/** Two-factor sign-in is on; only for the owner, `members.manage` and hub admins (S18-WS-4). */
	totp?: boolean;
	created: number;
};

export type InviteKind = 'workspace' | 'new_workspace' | 'ownership';

export type Invite = {
	id: string;
	kind: InviteKind;
	email: string;
	role: Role;
	permissions: Permission[];
	/** Set for an ownership invite listed at hub scope. */
	workspace: { id: string; name: string; slug: string } | null;
	created_ms: number;
	expires_ms: number;
	created_by: { id: string; name: string };
};

export type Session = {
	id: string;
	created_ms: number;
	last_seen_ms: number;
	ip: string;
	user_agent: string;
	current: boolean;
};

export type AdminUser = {
	id: string;
	email: string;
	name: string;
	is_admin: boolean;
	disabled: boolean;
	totp: boolean;
	created: number;
	last_seen_ms: number | null;
	memberships: number;
};

export type AuditEntry = {
	id: number;
	ts_ms: number;
	actor: {
		kind: 'user' | 'cli' | 'system' | 'telegram';
		id: string | null;
		name: string | null;
		email: string | null;
	};
	/** The name of the API token the actor used, null for the interface (S26-AUD-1). */
	token: string | null;
	ip: string;
	workspace: { id: string; slug: string } | null;
	action: string;
	target: { type: string; id: string };
	meta: Record<string, unknown>;
};

export type Settings = {
	public_url: string;
	machine_url: string;
	public_url_locked: boolean;
	machine_url_locked: boolean;
	effective_public_url: string;
	effective_machine_url: string;
	self_backup_cron: string;
	self_backup_keep: number;
	retention_raw_h: number;
	retention_1m_d: number;
	retention_1h_d: number;
	retention_containers_1h_d: number;
	retention_checks_d: number;
	retention_checks_1h_d: number;
	retention_incidents_d: number;
	retention_runs_d: number;
	retention_audit_d: number;
	ssl_warn_d: number;
	ssl_crit_d: number;
	domain_warn_d: number;
	domain_crit_d: number;
	updated: number;
};

/** POST /join/view (S0-INV-4, S6-INV-3): what an invite link grants. */
export type JoinView = {
	kind: InviteKind;
	/** Null for a new-workspace invite: the invitee names it. */
	workspace: { name: string; slug: string } | null;
	role: Role;
	permissions: Permission[];
	email: string;
	inviter: { name: string };
	expires_ms: number;
};

/** POST /join/accept (S0-INV-5, S0-INV-6); name and password only when signed out. */
export type JoinAccept = {
	token: string;
	name?: string;
	password?: string;
	/** A new-workspace invite only. */
	workspace_name?: string;
	workspace_slug?: string;
	lang?: Lang;
	tz?: string;
};

// Field definitions of the admin settings sections (S0-SET-1, ranges from the settings DDL and
// the later stages' 03-api.md). A field whose key is absent from the hub's answer belongs to a
// stage this hub does not run yet and is hidden.
import type { HubSettings } from '#lib/api/types/admin.js';

export type FieldKey = Extract<keyof HubSettings, string>;
export type FieldDef = {
	key: FieldKey;
	kind: 'number' | 'text';
	unit?: 'h' | 'd';
	min?: number;
	max?: number;
	mono?: boolean;
	/** Empty is a valid value with a meaning (machine URL = public URL). */
	optional?: boolean;
	/** Rows of one group sit in one card under the group's title (`admin.set.g.<group>`). */
	group?: string;
	/** A text input in a row: wide for lists, narrow for short values. */
	wide?: boolean;
};

/** Consecutive fields of the same group, in order; fields without a group form their own runs. */
export function groupFields(defs: FieldDef[]): { group: string | undefined; defs: FieldDef[] }[] {
	const out: { group: string | undefined; defs: FieldDef[] }[] = [];
	for (const d of defs) {
		const last = out.at(-1);
		if (last && last.group === d.group) last.defs.push(d);
		else out.push({ group: d.group, defs: [d] });
	}
	return out;
}

export const URL_FIELDS: FieldDef[] = [
	{ key: 'public_url', kind: 'text', mono: true },
	{ key: 'machine_url', kind: 'text', mono: true, optional: true }
];

export const RETENTION_FIELDS: FieldDef[] = [
	{ key: 'retention_raw_h', kind: 'number', unit: 'h', min: 1, max: 720, group: 'metrics' },
	{ key: 'retention_1m_d', kind: 'number', unit: 'd', min: 1, max: 90, group: 'metrics' },
	{ key: 'retention_1h_d', kind: 'number', unit: 'd', min: 1, max: 3650, group: 'metrics' },
	{
		key: 'retention_containers_1h_d',
		kind: 'number',
		unit: 'd',
		min: 1,
		max: 3650,
		group: 'metrics'
	},
	{ key: 'retention_checks_d', kind: 'number', unit: 'd', min: 1, max: 90, group: 'checks' },
	{ key: 'retention_checks_1h_d', kind: 'number', unit: 'd', min: 1, max: 3650, group: 'checks' },
	{ key: 'retention_incidents_d', kind: 'number', unit: 'd', min: 1, max: 3650, group: 'history' },
	{
		key: 'retention_notifications_d',
		kind: 'number',
		unit: 'd',
		min: 1,
		max: 3650,
		group: 'history'
	},
	{ key: 'retention_commands_d', kind: 'number', unit: 'd', min: 1, max: 3650, group: 'history' },
	{ key: 'retention_runs_d', kind: 'number', unit: 'd', min: 1, max: 3650, group: 'history' },
	{ key: 'retention_audit_d', kind: 'number', unit: 'd', min: 365, max: 3650, group: 'history' }
];

export const THRESHOLD_FIELDS: FieldDef[] = [
	{ key: 'ssl_warn_d', kind: 'number', unit: 'd', min: 1, max: 365, group: 'ssl' },
	{ key: 'ssl_crit_d', kind: 'number', unit: 'd', min: 1, max: 365, group: 'ssl' },
	{ key: 'domain_warn_d', kind: 'number', unit: 'd', min: 1, max: 365, group: 'domain' },
	{ key: 'domain_crit_d', kind: 'number', unit: 'd', min: 1, max: 365, group: 'domain' }
];

export const AGENT_FIELDS: FieldDef[] = [
	{ key: 'netcheck_targets', kind: 'text', mono: true, wide: true },
	{ key: 'agent_min_version', kind: 'text', mono: true, optional: true }
];

export const BACKUP_FIELDS: FieldDef[] = [
	{ key: 'self_backup_cron', kind: 'text', mono: true },
	{ key: 'self_backup_keep', kind: 'number', min: 1, max: 90 }
];

/** Pairs where the critical value must stay below the warning value. */
const PAIRS: [FieldKey, FieldKey][] = [
	['ssl_warn_d', 'ssl_crit_d'],
	['domain_warn_d', 'domain_crit_d']
];

export type ConfirmAction = 'settings.urls' | 'settings.netcheck' | 'settings.retention';

/**
 * The confirmation a PATCH body needs, if any (S0-SET-2, S0-SET-5, S1-NET-5): one that changes the network
 * check targets takes `settings.netcheck`, which covers the addresses too, and both cover a lowered limit and a
 * changed self-backup schedule.
 */
export function confirmFor(
	body: Record<string, string | number>,
	current: HubSettings
): ConfirmAction | undefined {
	if ('netcheck_targets' in body) return 'settings.netcheck';
	if ('public_url' in body || 'machine_url' in body) return 'settings.urls';
	const lowered = [...RETENTION_FIELDS, ...BACKUP_FIELDS].some(
		(f) => f.kind === 'number' && f.key in body && Number(body[f.key]) < Number(current[f.key])
	);
	return lowered || 'self_backup_cron' in body ? 'settings.retention' : undefined;
}

/** Input values; a number input binds numbers (or null when empty). */
export type Draft = Record<string, string | number | null>;

export function toDraft(s: HubSettings, defs: FieldDef[]): Draft {
	const d: Draft = {};
	for (const f of defs) if (s[f.key] !== undefined) d[f.key] = String(s[f.key]);
	return d;
}

/**
 * Validates the draft and returns the changed fields as the PATCH body, or field error codes
 * ('required', 'out_of_range', 'crit_below_warn').
 */
export function diff(
	s: HubSettings,
	defs: FieldDef[],
	draft: Draft
): { body: Record<string, string | number>; errors: Record<string, string> } {
	const body: Record<string, string | number> = {};
	const errors: Record<string, string> = {};
	const values: Record<string, string | number> = {};
	for (const f of defs) {
		if (!(f.key in draft)) continue;
		const v = draft[f.key];
		const raw = v == null ? '' : String(v).trim();
		if (f.kind === 'number') {
			const n = Number(raw);
			if (raw === '') errors[f.key] = 'required';
			else if (!Number.isInteger(n) || n < (f.min ?? -Infinity) || n > (f.max ?? Infinity))
				errors[f.key] = 'out_of_range';
			values[f.key] = n;
		} else {
			if (raw === '' && !f.optional) errors[f.key] = 'required';
			values[f.key] = raw;
		}
		if (!errors[f.key] && values[f.key] !== s[f.key]) body[f.key] = values[f.key];
	}
	for (const [warn, crit] of PAIRS) {
		if (!(warn in values) || !(crit in values) || errors[warn] || errors[crit]) continue;
		if (Number(values[crit]) >= Number(values[warn])) errors[crit] = 'crit_below_warn';
	}
	return { body, errors };
}

// Privacy change history of an error project (spec 4.5): the hub audits every project PATCH as
// `error_project.update` with the old and new value of each privacy setting. The log is read for this
// project only (`target`, S0-AUD-1); updates that changed no privacy setting are dropped here.
import type { Page } from '#lib/api/http.js';
import type { AuditEntry } from '#lib/api/types/core.js';

export const PRIVACY_FIELDS = [
	'scrub_enabled',
	'ip_mode',
	'keep_email',
	'keep_extra',
	'alert_include_message'
] as const;
export type PrivacyField = (typeof PRIVACY_FIELDS)[number];
/** The settings form's label of each field. */
export const PRIVACY_LABELS: Record<PrivacyField, string> = {
	scrub_enabled: 'errors.privacy.scrub',
	ip_mode: 'errors.privacy.ip',
	keep_email: 'errors.privacy.email',
	keep_extra: 'errors.privacy.extra',
	alert_include_message: 'errors.privacy.alert_message'
};
export type PrivacyChange = { field: PrivacyField; from: string | boolean; to: string | boolean };
export type PrivacyRow = Pick<AuditEntry, 'id' | 'ts_ms' | 'actor'> & { changes: PrivacyChange[] };

const isValue = (v: unknown): v is string | boolean =>
	typeof v === 'string' || typeof v === 'boolean';

function change(field: PrivacyField, v: unknown): PrivacyChange | null {
	if (typeof v !== 'object' || v === null || !('from' in v) || !('to' in v)) return null;
	return isValue(v.from) && isValue(v.to) ? { field, from: v.from, to: v.to } : null;
}

export function privacyChanges(entries: AuditEntry[], projectId: string): PrivacyRow[] {
	const out: PrivacyRow[] = [];
	for (const e of entries) {
		if (e.action !== 'error_project.update' || e.target.id !== projectId) continue;
		const changes = PRIVACY_FIELDS.map((f) => change(f, e.meta[f])).filter(
			(c): c is PrivacyChange => c !== null
		);
		if (changes.length) out.push({ id: e.id, ts_ms: e.ts_ms, actor: e.actor, changes });
	}
	return out;
}

/** The audit log query of one page of a project's updates. */
export const privacyQuery = (projectId: string, cursor: string | null) => ({
	action: 'error_project.update',
	target: projectId,
	limit: 50,
	cursor
});

/** At most this many log pages per call, so a busy workspace log is never read whole at once. */
const MAX_PAGES = 5;

/**
 * Reads log pages from `cursor` until `want` privacy rows of the project are found, the log ends or
 * MAX_PAGES were read. `cursor` of the result continues the reading (null at the end).
 */
export async function collectPrivacy(
	fetchPage: (cursor: string | null) => Promise<Page<AuditEntry>>,
	projectId: string,
	cursor: string | null,
	want: number
): Promise<{ rows: PrivacyRow[]; cursor: string | null }> {
	const rows: PrivacyRow[] = [];
	let next = cursor;
	for (let i = 0; i < MAX_PAGES; i++) {
		const p = await fetchPage(next);
		rows.push(...privacyChanges(p.items, projectId));
		next = p.next_cursor;
		if (!next || rows.length >= want) break;
	}
	return { rows, cursor: next };
}

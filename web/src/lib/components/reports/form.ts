// The form of a report schedule: its state, what it sends and what it refuses before sending (S21-SCH-1).
import type { Lang } from '#lib/api/types/core.js';
import type { ReportSchedule, ReportScope } from '#lib/api/types/reports.js';
import type { ScheduleDraft } from './api.js';

/** How a report goes out, by a schedule or once. */
export type Delivery = Pick<ScheduleDraft, 'form' | 'lang' | 'channel_ids'>;
export type ScopeForm = { scope: ReportScope; group_id: string; site_ids: string[] };
export type ScheduleForm = Omit<ScheduleDraft, 'group_id' | 'site_ids' | 'hour'> &
	ScopeForm & { hour: string };

export const allSites = (): ScopeForm => ({ scope: 'all', group_id: '', site_ids: [] });

export const scopeOf = (
	s: Pick<ReportSchedule, 'scope' | 'group_id' | 'site_ids'> | undefined
): ScopeForm =>
	s
		? { scope: s.scope, group_id: s.group_id ?? '', site_ids: [...(s.site_ids ?? [])] }
		: allSites();

export const emptySchedule = (time_zone: string, lang: Lang): ScheduleForm => ({
	name: '',
	...allSites(),
	period: 'month',
	hour: '9',
	time_zone,
	lang,
	form: 'full',
	channel_ids: []
});

export const formFromSchedule = (s: ReportSchedule): ScheduleForm => ({
	name: s.name,
	...scopeOf(s),
	period: s.period,
	hour: String(s.hour),
	time_zone: s.time_zone,
	lang: s.lang,
	form: s.form,
	channel_ids: [...s.channel_ids]
});

export const toDraft = (f: ScheduleForm): ScheduleDraft => ({
	...f,
	name: f.name.trim(),
	hour: Number(f.hour),
	group_id: f.scope === 'group' ? f.group_id : null,
	site_ids: f.scope === 'chosen' ? f.site_ids : null
});

/** Field name to error code, with the codes of the hub. */
export function scopeErrors(f: ScopeForm): Record<string, string> {
	if (f.scope === 'group' && !f.group_id) return { group_id: 'required' };
	if (f.scope === 'chosen' && !f.site_ids.length) return { site_ids: 'required' };
	return {};
}

export function channelErrors(ids: string[]): Record<string, string> {
	if (!ids.length) return { channel_ids: 'required' };
	return ids.length > 10 ? { channel_ids: 'too_many' } : {};
}

export function validate(f: ScheduleForm): Record<string, string> {
	const errors = { ...scopeErrors(f), ...channelErrors(f.channel_ids) };
	if (!f.name.trim()) errors.name = 'required';
	return errors;
}

/** The sites of a report's query. */
export const scopeQuery = (f: ScopeForm) => ({
	group: f.scope === 'group' ? f.group_id : undefined,
	sites: f.scope === 'chosen' ? f.site_ids : undefined
});

/** The sites of a report that was sent once, from the link in its message. */
export function scopeFromLink(asked: Pick<URLSearchParams, 'get'>): ScopeForm {
	const group_id = asked.get('group') ?? '';
	const site_ids = (asked.get('sites') ?? '').split(',').filter(Boolean);
	if (group_id) return { scope: 'group', group_id, site_ids: [] };
	return site_ids.length ? { scope: 'chosen', group_id: '', site_ids } : allSites();
}

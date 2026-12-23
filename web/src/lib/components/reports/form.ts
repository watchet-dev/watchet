// The form of a report schedule: its state, what it sends and what it refuses before sending (S21-SCH-1).
import type { Lang } from '#lib/api/types/core.js';
import type { ReportSchedule, ReportScope } from '#lib/api/types/reports.js';
import type { ScheduleDraft } from './api.js';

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

export function validate(f: ScheduleForm): Record<string, string> {
	const errors = scopeErrors(f);
	if (!f.name.trim()) errors.name = 'required';
	if (!f.channel_ids.length) errors.channel_ids = 'required';
	else if (f.channel_ids.length > 10) errors.channel_ids = 'too_many';
	return errors;
}

/** The sites of a report's query. */
export const scopeQuery = (f: ScopeForm) => ({
	group: f.scope === 'group' ? f.group_id : undefined,
	sites: f.scope === 'chosen' ? f.site_ids : undefined
});

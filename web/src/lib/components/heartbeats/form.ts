// The add/edit heartbeat form: its state, defaults, checks done before sending and the conversion
// to the API draft (S10-HB-1). The hub validates again; its field errors replace these.
import type { Heartbeat, HeartbeatDraft, ScheduleKind } from '#lib/api/types/heartbeats.js';
import { nextRuns } from '#lib/components/backups/cron.js';
import { splitSpan, UNIT_S, type Unit } from './format.js';

export type HeartbeatForm = {
	name: string;
	kind: ScheduleKind;
	period: number | null;
	periodUnit: Unit;
	cron: string;
	tz: string;
	grace: number | null;
	graceUnit: Unit;
	/** Group id, '' = no group. */
	group_id: string;
};

/** Period and grace bounds of the hub (S10-HB-1): one minute to 31 days. */
export const MIN_S = 60;
export const MAX_S = 31 * 86_400;
export const DEFAULT_CRON = '0 3 * * *';

export const seconds = (value: number | null, unit: Unit) =>
	value == null ? NaN : Math.round(value * UNIT_S[unit]);

/** A new heartbeat: once a day with an hour of grace, as the hub defaults. */
export function emptyForm(tz: string): HeartbeatForm {
	return {
		name: '',
		kind: 'period',
		period: 1,
		periodUnit: 'd',
		cron: DEFAULT_CRON,
		tz,
		grace: 1,
		graceUnit: 'h',
		group_id: ''
	};
}

export function formFromHeartbeat(h: Heartbeat, tz: string): HeartbeatForm {
	const period = splitSpan(h.period_s || 86_400);
	const grace = splitSpan(h.grace_s);
	return {
		name: h.name,
		kind: h.schedule_kind,
		period: period.value,
		periodUnit: period.unit,
		cron: h.cron || DEFAULT_CRON,
		tz: h.time_zone || tz,
		grace: grace.value,
		graceUnit: grace.unit,
		group_id: h.group_id ?? ''
	};
}

/** The draft sends only the chosen kind's fields; the hub refuses the other kind's. */
export function toDraft(f: HeartbeatForm): HeartbeatDraft {
	const base = {
		name: f.name.trim(),
		schedule_kind: f.kind,
		grace_s: seconds(f.grace, f.graceUnit),
		group_id: f.group_id || null
	};
	if (f.kind === 'period') return { ...base, period_s: seconds(f.period, f.periodUnit) };
	return { ...base, cron: f.cron.trim(), time_zone: f.tz.trim() };
}

/** Field error codes keyed by API field name; empty when the form can be sent. */
export function validate(f: HeartbeatForm): Record<string, string> {
	const out: Record<string, string> = {};
	const inRange = (s: number) => Number.isFinite(s) && s >= MIN_S && s <= MAX_S;
	if (!f.name.trim()) out.name = 'required';
	if (!inRange(seconds(f.grace, f.graceUnit))) out.grace_s = 'out_of_range';
	if (f.kind === 'period' && !inRange(seconds(f.period, f.periodUnit)))
		out.period_s = 'out_of_range';
	if (f.kind === 'cron' && !f.cron.trim()) out.cron = 'required';
	if (f.kind === 'cron' && !f.tz.trim()) out.time_zone = 'required';
	return out;
}

/** The next three runs of a cron schedule; none for an expression or zone the browser cannot read. */
export function cronPreview(expr: string, tz: string, now: number): number[] {
	try {
		return nextRuns(expr, tz.trim(), now);
	} catch {
		// Intl refuses an unknown time zone; the hub reports it on save.
		return [];
	}
}

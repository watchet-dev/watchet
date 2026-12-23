// The window form: its state, what it sends and what it refuses before sending (S20-WIN-1).
import type {
	MaintenanceRun,
	MaintenanceWindow,
	RunObjectType,
	WindowObject,
	WindowRepeat
} from '#lib/api/types/maintenance.js';

export const REPEATS: WindowRepeat[] = ['once', 'daily', 'weekly', 'monthly'];
export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const;
/** Lengths offered by "Start now", in minutes. */
export const START_MINUTES = [15, 30, 60, 120, 240] as const;

export type WindowForm = {
	name: string;
	repeat: WindowRepeat;
	start: string;
	time_zone: string;
	hours: string;
	minutes: string;
	weekdays: number[];
	until: string;
	all: boolean;
	items: WindowObject[];
};

export type WindowDraft = Pick<
	MaintenanceWindow,
	'name' | 'repeat' | 'start' | 'time_zone' | 'duration_min' | 'weekdays' | 'until' | 'all'
> & { items: WindowObject[] };

export function emptyForm(zone: string, start: string): WindowForm {
	return {
		name: '',
		repeat: 'once',
		start,
		time_zone: zone,
		hours: '1',
		minutes: '0',
		weekdays: [],
		until: '',
		all: true,
		items: []
	};
}

export function formFromWindow(w: MaintenanceWindow): WindowForm {
	return {
		name: w.name,
		repeat: w.repeat,
		start: w.start,
		time_zone: w.time_zone,
		hours: String(Math.floor(w.duration_min / 60)),
		minutes: String(w.duration_min % 60),
		weekdays: [...w.weekdays],
		until: w.until ?? '',
		all: w.all,
		items: w.items.map((o) => ({ ...o }))
	};
}

/** Whole minutes of the two fields, null when one is not a number. */
export function durationOf(f: Pick<WindowForm, 'hours' | 'minutes'>): number | null {
	const parts = [f.hours, f.minutes].map((v) => (v.trim() === '' ? 0 : Number(v)));
	if (parts.some((v) => !Number.isInteger(v) || v < 0)) return null;
	return parts[0] * 60 + parts[1];
}

export function toDraft(f: WindowForm): WindowDraft {
	return {
		name: f.name.trim(),
		repeat: f.repeat,
		start: f.start,
		time_zone: f.time_zone,
		duration_min: durationOf(f) ?? 0,
		weekdays: f.repeat === 'weekly' ? [...f.weekdays].sort((a, b) => a - b) : [],
		until: f.repeat !== 'once' && f.until ? f.until : null,
		all: f.all,
		items: f.all ? [] : f.items.map(({ type, id }) => ({ type, id }))
	};
}

/** Field name to error code, with the codes of the hub. */
export function validate(f: WindowForm): Record<string, string> {
	const errors: Record<string, string> = {};
	const minutes = durationOf(f);
	if (!f.name.trim()) errors.name = 'required';
	if (!f.start) errors.start = 'required';
	if (minutes == null || minutes < 1 || minutes > (f.repeat === 'daily' ? 1440 : 10080))
		errors.duration_min = 'out_of_range';
	if (f.repeat === 'weekly' && !f.weekdays.length) errors.weekdays = 'required';
	if (!f.all && !f.items.length) errors.items = 'required';
	return errors;
}

/** The end of the running maintenance that covers an object, null when none does. */
export function coveredUntil(
	running: MaintenanceRun[],
	type: RunObjectType,
	id: string
): number | null {
	const ends = running
		.filter((r) => r.all || r.items?.some((o) => o.type === type && o.id === id))
		.map((r) => r.end_ms);
	return ends.length ? Math.max(...ends) : null;
}

/**
 * Request ids of one open form: the same draft sent again keeps its id, so the hub makes one window; a changed
 * draft gets a new one, so the hub does not answer with the window of the earlier send (S20-API-3).
 */
export function requestIds(): (draft: unknown) => string {
	let sent = '';
	let rid = '';
	return (draft) => {
		const body = JSON.stringify(draft);
		if (body !== sent) {
			sent = body;
			rid = Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) => n.toString(36)).join('-');
		}
		return rid;
	};
}

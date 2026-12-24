// The days of a report as `YYYY-MM-DD`, both ends included, counted from today in the report's zone.
export const PRESETS = ['last_month', 'this_month', 'last_week', 'last_30', 'custom'] as const;
export type Preset = (typeof PRESETS)[number];
export type Days = { from: string; to: string };

const DAY = 86_400_000;
const parse = (day: string) => new Date(`${day}T00:00:00Z`);
const iso = (d: Date) => d.toISOString().slice(0, 10);
const add = (d: Date, days: number) => new Date(d.getTime() + days * DAY);

/** The zone a link asks for, else the user's own: a browser throws on a name it does not know. */
export function zoneOr(asked: string | null, own: string): string {
	if (!asked) return own;
	try {
		today(asked);
		return asked;
	} catch {
		return own;
	}
}

/** Today in a zone. */
export function today(zone: string, now = Date.now()): string {
	return new Intl.DateTimeFormat('en-CA', { timeZone: zone }).format(now);
}

export function daysOf(preset: Exclude<Preset, 'custom'>, now: string): Days {
	const d = parse(now);
	const month = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), 1));
	if (preset === 'this_month') return { from: iso(month), to: now };
	if (preset === 'last_30') return { from: iso(add(d, -29)), to: now };
	if (preset === 'last_week') {
		const monday = add(d, -((d.getUTCDay() + 6) % 7));
		return { from: iso(add(monday, -7)), to: iso(add(monday, -1)) };
	}
	return {
		from: iso(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() - 1, 1))),
		to: iso(add(month, -1))
	};
}

/** The preset that gives these days, else `custom`. */
export const presetOf = (days: Days, now: string): Preset =>
	PRESETS.find((p) => {
		if (p === 'custom') return true;
		const x = daysOf(p, now);
		return x.from === days.from && x.to === days.to;
	}) ?? 'custom';

/** Whether the hub takes the days: 1 to 366 of them (S21-REP-1). */
export function validDays(d: Days): boolean {
	const length = (parse(d.to).getTime() - parse(d.from).getTime()) / DAY + 1;
	return length >= 1 && length <= 366;
}

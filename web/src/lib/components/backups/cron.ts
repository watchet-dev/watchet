// Five-field cron (minute hour day-of-month month day-of-week) evaluated in a time zone, for the
// edit sheet's "next 3 runs" preview and the schedule's human text. The hub validates the schedule
// (S5-VAL-1); this is only a preview, so an expression it cannot read gives no runs.

type Field = Set<number>;
export type Cron = {
	min: Field;
	hour: Field;
	dom: Field;
	mon: Field;
	dow: Field;
	domAny: boolean;
	dowAny: boolean;
};

const RANGES: [number, number][] = [
	[0, 59],
	[0, 23],
	[1, 31],
	[1, 12],
	[0, 7]
];

/** One cron field: `*`, `5`, `1-5`, `*\/15`, `1-30/5`, lists of those. */
function field(src: string, [lo, hi]: [number, number]): Field | null {
	const out: Field = new Set();
	for (const part of src.split(',')) {
		const [range, stepSrc] = part.split('/');
		const step = stepSrc === undefined ? 1 : Number(stepSrc);
		if (!Number.isInteger(step) || step < 1) return null;
		let a = lo;
		let b = hi;
		if (range !== '*') {
			const [x, y] = range.split('-');
			a = Number(x);
			b = y === undefined ? (stepSrc === undefined ? a : hi) : Number(y);
		}
		if (!Number.isInteger(a) || !Number.isInteger(b) || a < lo || b > hi || a > b) return null;
		for (let v = a; v <= b; v += step) out.add(v);
	}
	return out;
}

export function parseCron(expr: string): Cron | null {
	const parts = expr.trim().split(/\s+/);
	if (parts.length !== 5) return null;
	const f = parts.map((p, i) => field(p, RANGES[i]));
	if (f.some((x) => x === null)) return null;
	const [min, hour, dom, mon, dow] = f as Field[];
	if (dow.has(7)) dow.add(0);
	return { min, hour, dom, mon, dow, domAny: parts[2] === '*', dowAny: parts[4] === '*' };
}

const fmtCache = new Map<string, Intl.DateTimeFormat>();
function zoned(ms: number, tz: string) {
	let f = fmtCache.get(tz);
	if (!f) {
		f = new Intl.DateTimeFormat('en-US', {
			timeZone: tz,
			hourCycle: 'h23',
			year: 'numeric',
			month: 'numeric',
			day: 'numeric',
			weekday: 'short',
			hour: 'numeric',
			minute: 'numeric'
		});
		fmtCache.set(tz, f);
	}
	const p: Record<string, string> = {};
	for (const x of f.formatToParts(ms)) p[x.type] = x.value;
	const dow = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'].indexOf(p.weekday);
	return { mon: +p.month, dom: +p.day, dow, hour: +p.hour, min: +p.minute };
}

function dayMatches(c: Cron, z: ReturnType<typeof zoned>) {
	if (!c.mon.has(z.mon)) return false;
	// Standard cron: with both day fields restricted, either one matching is enough.
	if (c.domAny || c.dowAny) return c.dom.has(z.dom) && c.dow.has(z.dow);
	return c.dom.has(z.dom) || c.dow.has(z.dow);
}

const MIN = 60_000;

/** The next `count` slots strictly after `from`, searched up to one year ahead. */
export function nextRuns(expr: string, tz: string, from: number, count = 3): number[] {
	const c = parseCron(expr);
	if (!c) return [];
	const out: number[] = [];
	let t = Math.floor(from / MIN) * MIN + MIN;
	const end = from + 366 * 24 * 60 * MIN;
	while (out.length < count && t < end) {
		const z = zoned(t, tz);
		if (!dayMatches(c, z)) t += (24 * 60 - (z.hour * 60 + z.min)) * MIN;
		else if (!c.hour.has(z.hour)) t += (60 - z.min) * MIN;
		else if (!c.min.has(z.min)) t += MIN;
		else {
			out.push(t);
			t += MIN;
		}
	}
	return out;
}

export type ScheduleText =
	| { kind: 'daily'; time: string }
	| { kind: 'weekly'; time: string; day: number }
	| { kind: 'hours'; n: number }
	| { kind: 'cron' };

const pad = (n: number) => String(n).padStart(2, '0');

/** A human reading of the common shapes; anything else is shown as the cron text. */
export function describeSchedule(expr: string): ScheduleText {
	const p = expr.trim().split(/\s+/);
	if (p.length !== 5 || p[2] !== '*' || p[3] !== '*') return { kind: 'cron' };
	const [m, h, , , d] = p;
	if (!/^\d+$/.test(m)) return { kind: 'cron' };
	const every = /^\*\/(\d+)$/.exec(h);
	if (every && d === '*') return { kind: 'hours', n: Number(every[1]) };
	if (!/^\d+$/.test(h)) return { kind: 'cron' };
	const time = `${pad(Number(h))}:${pad(Number(m))}`;
	if (d === '*') return { kind: 'daily', time };
	if (/^[0-7]$/.test(d)) return { kind: 'weekly', time, day: Number(d) % 7 };
	return { kind: 'cron' };
}

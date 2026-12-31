// Pure logic of the temperature chart: the order of its lines and the alert thresholds that apply to them.
import type { LatestTemp, TempKind, TempSeries } from '#lib/api/types/servers.js';

const ORDER: Record<TempKind, number> = { cpu: 0, disk: 1, other: 2 };

/** Lines shown at first; the legend turns the others on. The palette has five colors (docs/design/app.md). */
export const VISIBLE_SENSORS = 5;

export type SensorLine = {
	name: string;
	kind: TempKind;
	avg: (number | null)[];
	max: (number | null)[];
};

/** The sensors as chart lines: the CPU, then the disks, then the other chips, each by name. */
export const sensorLines = (sensors: TempSeries['sensors']): SensorLine[] =>
	Object.entries(sensors)
		.map(([name, s]) => ({ name, ...s }))
		.sort(
			(a, b) =>
				ORDER[a.kind] - ORDER[b.kind] || a.name.localeCompare(b.name, undefined, { numeric: true })
		);

/** The first bucket at or after `since`, 0 without one. */
export function cutBefore(history: { ts_ms: number[]; step_s: number }, since: number | undefined) {
	const start = history.ts_ms.findIndex(
		(ts) => since != null && ts + history.step_s * 1000 > since
	);
	return Math.max(0, start);
}

/**
 * The history from `since` on, the first metric sample of the range: the other charts of the page start there, so on
 * a new server the time axes line up. The hub answers with the whole range (S3-API-11).
 */
export function historySince(history: TempSeries, since: number | undefined): TempSeries {
	const start = cutBefore(history, since);
	if (start === 0) return history;
	const cut = <T>(values: T[]) => values.slice(start);
	return {
		...history,
		ts_ms: cut(history.ts_ms),
		sensors: Object.fromEntries(
			Object.entries(history.sensors).map(([name, s]) => [
				name,
				{ ...s, avg: cut(s.avg), max: cut(s.max) }
			])
		)
	};
}

/** The hottest current reading of one kind, or of every sensor; null without a reading. */
export function hottest(temps: LatestTemp[], kind?: TempKind): number | null {
	const values = temps
		.filter((x) => kind == null || x.kind === kind)
		.map((x) => x.c)
		.filter((c): c is number => c != null);
	return values.length ? Math.max(...values) : null;
}

/** Thresholds of the kinds that have a line, one entry for equal values. */
export function tempThresholds(
	lines: Pick<SensorLine, 'kind'>[],
	limits: { cpu: number | null; disk: number | null }
): { value: number; kinds: ('cpu' | 'disk')[] }[] {
	const out: { value: number; kinds: ('cpu' | 'disk')[] }[] = [];
	for (const kind of ['cpu', 'disk'] as const) {
		const value = limits[kind];
		if (value == null || !lines.some((l) => l.kind === kind)) continue;
		const same = out.find((x) => x.value === value);
		if (same) same.kinds.push(kind);
		else out.push({ value, kinds: [kind] });
	}
	return out;
}

// Pure logic of the fan chart (S25-FAN-5).
import type { FanSeries } from '#lib/api/types/servers.js';

export type FanLine = { name: string; avg: (number | null)[] };

const turns = (l: FanLine) => l.avg.some((v) => v != null && v > 0);

/**
 * The fans as chart lines by name, those that turned in the range first: a board also lists its empty fan headers,
 * which always read 0, and must not hide a real fan behind them.
 */
export const fanLines = (fans: FanSeries['fans']): FanLine[] =>
	Object.entries(fans)
		.map(([name, s]) => ({ name, avg: s.avg }))
		.sort(
			(a, b) =>
				Number(turns(b)) - Number(turns(a)) ||
				a.name.localeCompare(b.name, undefined, { numeric: true })
		);

/** Lines shown at first: the fans that turned, at most the five colors of the palette; one line when none did. */
export const visibleFans = (lines: FanLine[]): number =>
	Math.min(5, Math.max(1, lines.filter(turns).length));

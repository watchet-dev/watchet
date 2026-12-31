// Pure logic of the container history drawer (S25-CH-5).
import type { ContainerSeries } from '#lib/api/types/servers.js';

const COLUMNS = ['cpu', 'cpu_max', 'mem', 'mem_max'] as const;

/**
 * The history from its first value on, so that a container seen for ten minutes does not get a chart of an empty day;
 * null when the range has no value at all.
 */
export function fromFirstValue(history: ContainerSeries): ContainerSeries | null {
	const start = history.ts_ms.findIndex((_, i) => COLUMNS.some((c) => history[c][i] != null));
	if (start < 0) return null;
	const out = { ...history, ts_ms: history.ts_ms.slice(start) };
	for (const c of COLUMNS) out[c] = history[c].slice(start);
	return out;
}

/** Decimals of the processor axis: most containers use a small part of a percent of the host. */
export function cpuDigits(values: (number | null)[]): number {
	const max = Math.max(0, ...values.map((v) => v ?? 0));
	if (max < 1) return 2;
	return max < 10 ? 1 : 0;
}

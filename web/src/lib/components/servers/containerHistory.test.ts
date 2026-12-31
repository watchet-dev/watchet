import { describe, expect, it } from 'vitest';
import type { ContainerSeries } from '#lib/api/types/servers.js';
import { cpuDigits, fromFirstValue } from './containerHistory.js';

const history: ContainerSeries = {
	res: '1m',
	step_s: 60,
	ts_ms: [0, 60_000, 120_000, 180_000],
	cpu: [null, null, 1, null],
	cpu_max: [null, null, 2, null],
	mem: [null, 5, null, null],
	mem_max: [null, 6, null, null]
};

describe('container history', () => {
	it('S25-CH-5 starts at the first value and keeps the gaps after it', () => {
		expect(fromFirstValue(history)).toEqual({
			res: '1m',
			step_s: 60,
			ts_ms: [60_000, 120_000, 180_000],
			cpu: [null, 1, null],
			cpu_max: [null, 2, null],
			mem: [5, null, null],
			mem_max: [6, null, null]
		});
	});

	it('S25-CH-5 has nothing to draw without a value', () => {
		const none = [null, null, null, null];
		expect(
			fromFirstValue({ ...history, cpu: none, cpu_max: none, mem: none, mem_max: none })
		).toBeNull();
	});

	it('S25-CH-5 shows small processor shares with decimals', () => {
		expect(cpuDigits([null, 0.04])).toBe(2);
		expect(cpuDigits([3.2, 0.1])).toBe(1);
		expect(cpuDigits([42])).toBe(0);
		expect(cpuDigits([])).toBe(2);
	});
});

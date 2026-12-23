import { describe, expect, it } from 'vitest';
import type { TempSeries } from '#lib/api/types/servers.js';
import { historySince, hottest, sensorLines, tempThresholds } from './temperature.js';

const sensor = (kind: 'cpu' | 'disk' | 'other') => ({ kind, avg: [1], max: [2] });

describe('sensorLines', () => {
	it('orders the CPU, the disks by number, then the other chips', () => {
		const sensors: TempSeries['sensors'] = {
			acpitz: sensor('other'),
			nvme10: sensor('disk'),
			nvme2: sensor('disk'),
			CPU: sensor('cpu')
		};
		expect(sensorLines(sensors).map((l) => l.name)).toEqual(['CPU', 'nvme2', 'nvme10', 'acpitz']);
	});
	it('is empty without sensors', () => {
		expect(sensorLines({})).toEqual([]);
	});
});

describe('historySince', () => {
	const history: TempSeries = {
		res: '1m',
		step_s: 60,
		ts_ms: [0, 60_000, 120_000],
		sensors: { CPU: { kind: 'cpu', avg: [null, 41, 42], max: [null, 43, 44] } }
	};
	it('starts at the bucket that holds the first metric sample', () => {
		const cut = historySince(history, 90_000);
		expect(cut.ts_ms).toEqual([60_000, 120_000]);
		expect(cut.sensors.CPU).toEqual({ kind: 'cpu', avg: [41, 42], max: [43, 44] });
	});
	it('keeps the whole range without metric samples or when they are newer than it', () => {
		expect(historySince(history, undefined)).toEqual(history);
		expect(historySince(history, 600_000)).toEqual(history);
	});
});

describe('hottest', () => {
	const temps = [
		{ name: 'CPU', kind: 'cpu' as const, c: null },
		{ name: 'sda', kind: 'disk' as const, c: 31 },
		{ name: 'sdb', kind: 'disk' as const, c: 44.5 }
	];
	it('takes the highest reading of a kind and skips sensors without one', () => {
		expect(hottest(temps, 'disk')).toBe(44.5);
		expect(hottest(temps, 'cpu')).toBeNull();
		expect(hottest(temps)).toBe(44.5);
		expect(hottest([])).toBeNull();
	});
});

describe('tempThresholds', () => {
	const both = [{ kind: 'cpu' as const }, { kind: 'disk' as const }];
	it('keeps the thresholds of the kinds that have a line and an enabled rule', () => {
		expect(tempThresholds(both, { cpu: 80, disk: 70 })).toEqual([
			{ value: 80, kinds: ['cpu'] },
			{ value: 70, kinds: ['disk'] }
		]);
		expect(tempThresholds(both, { cpu: null, disk: 70 })).toEqual([{ value: 70, kinds: ['disk'] }]);
		expect(tempThresholds([{ kind: 'other' }], { cpu: 80, disk: 70 })).toEqual([]);
	});
	it('draws equal thresholds once', () => {
		expect(tempThresholds(both, { cpu: 75, disk: 75 })).toEqual([
			{ value: 75, kinds: ['cpu', 'disk'] }
		]);
	});
});

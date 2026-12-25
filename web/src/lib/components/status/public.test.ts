import { beforeEach, describe, expect, it } from 'vitest';
import { i18n } from '#lib/i18n/index.svelte.js';
import { barsOf, blockState, loadSlots, newest, pageLang, uptimeText } from './public.js';

beforeEach(() => {
	i18n.lang = 'en';
});

describe('pageLang', () => {
	it('S21-UI-2 keeps the language the team set', () => {
		expect(pageLang('ru', ['en-US'])).toBe('ru');
		expect(pageLang('en', ['ru'])).toBe('en');
	});

	it("S21-UI-2 takes the first of the visitor's languages it has, else English", () => {
		expect(pageLang('auto', ['ru-RU', 'en'])).toBe('ru');
		expect(pageLang('auto', ['en-GB', 'ru'])).toBe('en');
		expect(pageLang('auto', ['kk', 'RU', 'en'])).toBe('ru');
		expect(pageLang('auto', ['de-DE', 'fr'])).toBe('en');
		expect(pageLang('auto', [])).toBe('en');
	});
});

describe('barsOf', () => {
	it('S21-BLK-3 colors a day by its uptime and names maintenance', () => {
		const bars = barsOf({
			kind: 'site',
			days: [
				{ day: '2026-01-01' },
				{ day: '2026-01-02', uptime: 100 },
				{ day: '2026-01-03', uptime: 99.5 },
				{ day: '2026-01-04', uptime: 80 },
				{ day: '2026-01-05', uptime: 100, maintenance_s: 3600 },
				{ day: '2026-01-06', maintenance_s: 86400 },
				{ day: '2026-01-07', uptime: 99.49 }
			]
		});
		expect(bars.map((b) => b.tone)).toEqual([
			null,
			'success',
			'caution',
			'danger',
			'info',
			'info',
			'warning'
		]);
		expect(bars[3]).toMatchObject({ day: 'Jan 4', text: 'Uptime 80.00%' });
		expect(bars[4].text).toBe('Uptime 100.00%, maintenance 1h');
	});

	it('S21-BLK-4 shows a day by its backup and scales errors by the worst day', () => {
		const backup = barsOf({
			kind: 'backup_job',
			days: [
				{ day: '2026-01-01' },
				{ day: '2026-01-02', backup: 'ok' },
				{ day: '2026-01-03', backup: 'failed' }
			]
		});
		expect(backup.map((b) => b.tone)).toEqual([null, 'success', 'danger']);
		const errors = barsOf({
			kind: 'error_project',
			days: [
				{ day: '2026-01-01', events: 0 },
				{ day: '2026-01-02', events: 1 },
				{ day: '2026-01-03', events: 1000 }
			]
		});
		expect(errors.map((b) => b.height)).toEqual([0.04, 0.12, 1]);
		expect(errors.map((b) => b.text)).toEqual(['0 errors', '1 error', '1000 errors']);
	});
});

describe('loadSlots', () => {
	it('S21-BLK-4 leaves a gap where a server sent nothing', () => {
		const now = Date.parse('2026-01-02T12:07:00Z');
		const slots = loadSlots(
			[
				{ ts_ms: Date.parse('2026-01-02T12:00:00Z'), value: 30 },
				{ ts_ms: Date.parse('2026-01-02T11:30:00Z'), value: 10 },
				{ ts_ms: Date.parse('2026-01-01T12:00:00Z'), value: 99 }
			],
			now
		);
		expect(slots).toHaveLength(96);
		expect(slots.slice(-3).map((s) => s.value)).toEqual([10, null, 30]);
		expect(slots.filter((s) => s.value != null)).toHaveLength(2);
	});

	it('S21-BLK-4 calls a value current only while the server sends', () => {
		const at = Date.parse('2026-01-02T12:00:00Z');
		const later = (min: number) => newest(loadSlots([{ ts_ms: at, value: 30 }], at + min * 60_000));
		expect(later(20)).toMatchObject({ ts_ms: at, value: 30, current: true });
		expect(later(180)).toMatchObject({ ts_ms: at, value: 30, current: false });
		expect(newest(loadSlots([], at))).toBeNull();
	});
});

describe('states', () => {
	it('S21-WIN-1 reads trouble under maintenance as maintenance', () => {
		expect(blockState({ state: 'down', maintenance: true })).toBe('maintenance');
		expect(blockState({ state: 'down' })).toBe('down');
		expect(blockState({})).toBeNull();
	});

	it('S21-BLK-3 never rounds uptime up', () => {
		expect(uptimeText(99.996)).toBe('99.99%');
	});
});

import { describe, expect, it } from 'vitest';
import { componentLabel, healthRows } from './health.js';

describe('hub health rows', () => {
	it('lists the database first, then failing components, then the rest by name', () => {
		const rows = healthRows({
			ok: false,
			version: '1.0.0',
			db_ok: true,
			components: {
				network: { ok: true, detail: '' },
				disk: { ok: false, detail: 'free 1%' },
				checks: { ok: true, detail: '' },
				db_integrity: { ok: false, detail: 'page 3 corrupt' }
			}
		});
		expect(rows).toEqual([
			{ name: 'database', ok: true, detail: '' },
			{ name: 'db_integrity', ok: false, detail: 'page 3 corrupt' },
			{ name: 'disk', ok: false, detail: 'free 1%' },
			{ name: 'checks', ok: true, detail: '' },
			{ name: 'network', ok: true, detail: '' }
		]);
	});

	it('shows a failed database write probe', () => {
		const rows = healthRows({ ok: false, version: '', db_ok: false, components: {} });
		expect(rows).toEqual([{ name: 'database', ok: false, detail: '' }]);
	});
});

describe('names of the hub parts', () => {
	it('names a component and a background job, and keeps an unknown one', () => {
		expect(componentLabel('disk')).toBe('Disk space');
		expect(componentLabel('job:reports')).toBe('Background job reports');
		expect(componentLabel('later_part')).toBe('later_part');
	});
});

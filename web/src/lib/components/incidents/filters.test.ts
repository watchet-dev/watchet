import { describe, expect, it } from 'vitest';
import { incidentKinds, incidentsPath, keepKind } from './filters.js';

describe('incident filters', () => {
	it('S1-API-6 offers every workspace kind without a source, and only its own with one', () => {
		const all = incidentKinds('');
		expect(all).toContain('site_down');
		expect(all).toContain('backup_failed');
		expect(all).not.toContain('hub_health');
		expect(all).not.toContain('backup_storage_low');
		expect(incidentKinds('ssl')).toEqual([
			'ssl_expiry',
			'ssl_invalid',
			'ssl_unreachable',
			'domain_expiry'
		]);
	});

	it('drops a kind the new source cannot have', () => {
		expect(keepKind('site_down', 'site')).toBe('site_down');
		expect(keepKind('site_down', 'server')).toBe('');
		expect(keepKind('cpu', '')).toBe('cpu');
	});

	it('S1-API-6 puts only the set filters into the list path, the source id encoded', () => {
		expect(incidentsPath('acme', { state: 'all', source: '', sourceId: '', kind: '' })).toBe(
			'/w/acme/incidents'
		);
		expect(
			incidentsPath('acme', { state: 'open', source: 'site', sourceId: 'a b', kind: 'site_down' })
		).toBe('/w/acme/incidents?state=open&source_type=site&source_id=a+b&kind=site_down');
	});

	it('ignores a source id without a source type', () => {
		expect(incidentsPath('acme', { state: 'resolved', source: '', sourceId: 's1', kind: '' })).toBe(
			'/w/acme/incidents?state=resolved'
		);
	});
});

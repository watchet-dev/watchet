import { describe, expect, it } from 'vitest';
import { jobView, snapshotHref } from './links.js';

describe('job page links', () => {
	it('a run links to its snapshot on the Snapshots tab of its job', () => {
		const href = snapshotHref('acme', 'j 1', 'abc123');
		const url = new URL(href, 'http://hub');
		expect(url.pathname).toBe('/w/acme/backups/j%201');
		expect(jobView(url.searchParams)).toEqual({ tab: 'snapshots', snapshot: 'abc123' });
	});

	it('the job page opens on Runs without a tab in the URL', () => {
		expect(jobView(new URLSearchParams())).toEqual({ tab: 'runs', snapshot: null });
		expect(jobView(new URLSearchParams('tab=other'))).toEqual({ tab: 'runs', snapshot: null });
	});
});

import { describe, expect, it } from 'vitest';
import type { Summary } from '#lib/api/types/overview.js';
import { compactCount, navBadges, sumBadges } from './badges.js';

const base: Summary = {
	problems: [],
	recent: [],
	notices: [],
	workspace: { allow_private_targets: false, limits: {} },
	usage: {}
};
const sites = (down: number) => ({
	total: 10,
	up: 10 - down,
	down,
	degraded: 1,
	unknown: 0,
	paused: 0,
	rows: []
});
const ssl = (expired: number, invalid: number) => ({
	total: 5,
	pending: 0,
	ok: 5 - expired - invalid,
	expiring: 1,
	expired,
	invalid,
	error: 1
});
const servers = (offline: number) => ({
	total: 4,
	online: 4 - offline,
	offline,
	pending: 1,
	cards: []
});
const backups = (failed: number, missed: number) => ({
	jobs: 6,
	ok: 6 - failed - missed,
	failed,
	missed,
	running: 1,
	latest: []
});

describe('navBadges', () => {
	it('counts down sites with expired and invalid certificates, offline servers, failed and missed backups', () => {
		expect(
			navBadges({
				...base,
				sites: sites(2),
				ssl: ssl(1, 1),
				servers: servers(1),
				backups: backups(1, 2)
			})
		).toEqual({
			sites: { count: 4, tone: 'danger' },
			servers: { count: 1, tone: 'danger' },
			backups: { count: 3, tone: 'danger' }
		});
	});

	it('gives no badge where nothing is down, degraded and expiring included', () => {
		expect(
			navBadges({
				...base,
				sites: sites(0),
				ssl: ssl(0, 0),
				servers: servers(0),
				backups: backups(0, 0)
			})
		).toEqual({});
	});

	it('counts certificates alone when the sites tile failed', () => {
		expect(navBadges({ ...base, sites: null, ssl: ssl(1, 0) })).toEqual({
			sites: { count: 1, tone: 'danger' }
		});
	});

	it('gives no badge for modules that are absent or failed', () => {
		expect(navBadges({ ...base, servers: null, backups: null })).toEqual({});
	});
});

describe('compactCount', () => {
	it.each([
		[0, '0'],
		[7, '7'],
		[999, '999'],
		[1000, '1k'],
		[1284, '1.2k'],
		[12_399, '12.3k']
	])('%i reads %s', (n, text) => {
		expect(compactCount(n)).toBe(text);
	});
});

describe('sumBadges', () => {
	it('S0-NAV-6 adds up the problems of the hidden sections', () => {
		const badges = {
			sites: { count: 2, tone: 'danger' as const },
			servers: { count: 3, tone: 'danger' as const },
			backups: { count: 1, tone: 'danger' as const }
		};
		expect(sumBadges(badges, ['sites', 'servers', 'errors'])).toEqual({ count: 5, tone: 'danger' });
		expect(sumBadges(badges, ['errors'])).toBeUndefined();
		expect(sumBadges(badges, [])).toBeUndefined();
	});
});

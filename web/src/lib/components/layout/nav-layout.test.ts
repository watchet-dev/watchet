import { describe, expect, it } from 'vitest';
import type { NavLayout } from '#lib/api/types/core.js';
import {
	arrange,
	dropAt,
	HIDDEN_LINE,
	isHidden,
	isStandard,
	moved,
	STANDARD,
	withHidden
} from './nav-layout.js';

// The standard menu: four sections, then the group at the end (from order 80 on).
const items = [
	{ id: 'settings', order: 90 },
	{ id: 'overview', order: 0 },
	{ id: 'sites', order: 10 },
	{ id: 'servers', order: 30 },
	{ id: 'errors', order: 40 },
	{ id: 'notifications', order: 80 }
];
const ids = (layout: NavLayout, list = items) => arrange(list, layout).map((it) => it.id);
const layout = (order: string[], hidden: string[] = []): NavLayout => ({ order, hidden });

describe('arrange', () => {
	it('S0-NAV-4 shows the standard menu without a stored order', () => {
		expect(ids(STANDARD)).toEqual([
			'overview',
			'sites',
			'servers',
			'errors',
			'notifications',
			'settings'
		]);
	});

	it('S0-NAV-4 keeps the group at the end whatever the stored order says', () => {
		expect(
			ids(layout(['settings', 'errors', 'notifications', 'overview', 'servers', 'sites']))
		).toEqual(['errors', 'overview', 'servers', 'sites', 'settings', 'notifications']);
	});

	it('S0-NAV-4 puts a new section after its standard neighbour and drops unknown ids', () => {
		const more = [...items, { id: 'heartbeats', order: 20 }, { id: 'first', order: -1 }];
		expect(ids(layout(['errors', 'gone', 'sites', 'servers', 'overview']), more)).toEqual([
			'first',
			'errors',
			'sites',
			'heartbeats',
			'servers',
			'overview',
			'notifications',
			'settings'
		]);
	});
});

describe('hiding', () => {
	it('S0-NAV-4 never hides the overview', () => {
		const l = layout([], ['overview', 'sites']);
		expect(isHidden(l, 'overview')).toBe(false);
		expect(isHidden(l, 'sites')).toBe(true);
		expect(withHidden(STANDARD, 'overview', true)).toEqual(STANDARD);
	});

	it('S0-NAV-5 hides once and returns a section to its place', () => {
		const start = layout(['errors', 'sites', 'overview', 'servers']);
		const hidden = withHidden(withHidden(start, 'sites', true), 'sites', true);
		expect(hidden).toEqual({ ...start, hidden: ['sites'] });
		expect(withHidden(hidden, 'sites', false)).toEqual(start);
	});
});

describe('moved', () => {
	it('S0-NAV-5 puts a section before the row at the index, or after the last one', () => {
		const to = (index: number) =>
			ids(
				moved(items, STANDARD, 'servers', {
					hidden: false,
					peers: ['overview', 'sites', 'errors'],
					index
				})
			);
		expect(to(0).slice(0, 4)).toEqual(['servers', 'overview', 'sites', 'errors']);
		expect(to(1).slice(0, 4)).toEqual(['overview', 'servers', 'sites', 'errors']);
		expect(to(3).slice(0, 4)).toEqual(['overview', 'sites', 'errors', 'servers']);
	});

	it('S0-NAV-5 keeps sections the caller cannot see in their places', () => {
		// `sites` is not on screen, so it is not among the peers.
		const l = moved(items, STANDARD, 'errors', {
			hidden: false,
			peers: ['overview', 'servers'],
			index: 1
		});
		expect(ids(l).slice(0, 4)).toEqual(['overview', 'sites', 'errors', 'servers']);
	});

	it('S0-NAV-5 hides and returns by a move', () => {
		const hidden = moved(items, STANDARD, 'servers', { hidden: true, peers: [], index: 0 });
		expect(hidden).toEqual(layout([], ['servers']));
		const back = moved(items, hidden, 'servers', {
			hidden: false,
			peers: ['overview', 'sites', 'errors'],
			index: 0
		});
		expect(back.hidden).toEqual([]);
		expect(ids(back)[0]).toBe('servers');
	});

	it('S0-NAV-5 is the standard menu again once everything is back', () => {
		const away = moved(items, STANDARD, 'sites', {
			hidden: false,
			peers: ['overview', 'servers', 'errors'],
			index: 3
		});
		expect(isStandard(away)).toBe(false);
		const back = moved(items, away, 'sites', {
			hidden: false,
			peers: ['overview', 'servers', 'errors'],
			index: 1
		});
		expect(back).toEqual(STANDARD);
		expect(isStandard(back)).toBe(true);
	});
});

describe('dropAt', () => {
	// overview 0-40, sites 40-80, servers 80-120, gap 120-136, settings 136-176, heading 176-216, errors 216-256
	const lines = [
		{ key: 'overview', height: 40 },
		{ key: 'sites', height: 40 },
		{ key: 'servers', height: 40 },
		{ key: 'gap', height: 16 },
		{ key: 'settings', height: 40 },
		{ key: HIDDEN_LINE, height: 40 },
		{ key: 'errors', height: 40 }
	];
	const drop = (key: string, top: number, shown: string[], hidden: string[] | null) =>
		dropAt(lines, key, top, { shown, hidden });

	it('S0-NAV-5 changes places once a row is over half of its neighbour', () => {
		const at = (top: number) => drop('overview', top, ['sites', 'servers'], null);
		expect(at(0)).toEqual({ hidden: false, index: 0 });
		expect(at(20)).toEqual({ hidden: false, index: 0 });
		expect(at(21)).toEqual({ hidden: false, index: 1 });
		expect(at(61)).toEqual({ hidden: false, index: 2 });
	});

	it('S0-NAV-5 keeps a section in its group and the overview out of "Hidden"', () => {
		expect(drop('overview', 240, ['sites', 'servers'], null)).toEqual({ hidden: false, index: 2 });
		expect(drop('settings', 0, [], [])).toEqual({ hidden: false, index: 0 });
	});

	it('S0-NAV-5 hides below the heading and returns above it', () => {
		// Without `sites` the heading is at 136-176.
		expect(drop('sites', 156, ['overview', 'servers'], ['errors'])).toEqual({
			hidden: false,
			index: 2
		});
		expect(drop('sites', 157, ['overview', 'servers'], ['errors'])).toEqual({
			hidden: true,
			index: 0
		});
		expect(drop('sites', 197, ['overview', 'servers'], ['errors'])).toEqual({
			hidden: true,
			index: 1
		});
		expect(drop('errors', 90, ['overview', 'sites', 'servers'], [])).toEqual({
			hidden: false,
			index: 2
		});
	});
});

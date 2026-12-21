import { describe, expect, it } from 'vitest';
import type { Group } from '#lib/api/types/groups.js';
import {
	buildSections,
	groupParam,
	openItems,
	parseGroupFilter,
	withGroupParam
} from './sections.js';

const g = (id: string, name: string): Group => ({
	id,
	name,
	created: 0,
	updated: 0,
	counts: { sites: 0, ssl: 0, servers: 0, heartbeats: 0 }
});
const item = (id: string, group_id: string | null) => ({ id, group_id });
const groups = [g('b', 'beta'), g('a', 'Alpha'), g('c', 'gamma')];

describe('buildSections', () => {
	it('S17-UI-1 sorts sections by name ignoring case and puts items without a group last', () => {
		const s = buildSections(
			[item('1', null), item('2', 'c'), item('3', 'a'), item('4', 'b')],
			groups,
			'all'
		);
		expect(s.map((x) => x.group?.name ?? null)).toEqual(['Alpha', 'beta', 'gamma', null]);
		expect(s.map((x) => x.key)).toEqual(['a', 'b', 'c', 'none']);
	});

	it('S17-UI-1 hides empty sections', () => {
		const s = buildSections([item('1', 'a')], groups, 'all');
		expect(s.map((x) => x.key)).toEqual(['a']);
	});

	it('S17-UI-1 keeps the order of the items inside a section', () => {
		const s = buildSections([item('2', 'a'), item('1', 'a')], groups, 'all');
		expect(s[0].items.map((x) => x.id)).toEqual(['2', '1']);
	});

	it('S17-UI-1 filters to one group or to no group', () => {
		const items = [item('1', null), item('2', 'a'), item('3', 'b')];
		expect(buildSections(items, groups, 'b').map((x) => x.key)).toEqual(['b']);
		expect(buildSections(items, groups, 'none').map((x) => x.key)).toEqual(['none']);
	});

	it('S17-UI-1 shows one plain section when the workspace has no groups', () => {
		const s = buildSections([item('1', null), item('2', null)], [], 'all');
		expect(s).toHaveLength(1);
		expect(s[0].group).toBeNull();
		expect(buildSections([], [], 'all')).toEqual([]);
	});

	it('S17-UI-1 treats an unknown group id as no group', () => {
		const s = buildSections([item('1', 'gone')], groups, 'all');
		expect(s.map((x) => x.key)).toEqual(['none']);
	});
});

describe('group filter in the URL', () => {
	it('S17-UI-1 reads all, none and a known group id', () => {
		expect(parseGroupFilter(null, groups)).toBe('all');
		expect(parseGroupFilter('none', groups)).toBe('none');
		expect(parseGroupFilter('a', groups)).toBe('a');
	});

	it('S17-UI-1 falls back to all for an unknown id or without groups', () => {
		expect(parseGroupFilter('zzz', groups)).toBe('all');
		expect(parseGroupFilter('none', [])).toBe('all');
	});

	it('S17-UI-1 keeps the other parameters when it sets or drops the group', () => {
		const url = 'http://x.test/w/a/sites?status=down';
		expect(withGroupParam(url, 'g1')).toBe('http://x.test/w/a/sites?status=down&group=g1');
		expect(withGroupParam('http://x.test/w/a/sites?group=g1&state=ok', 'all')).toBe(
			'http://x.test/w/a/sites?state=ok'
		);
	});

	it('S17-UI-1 writes nothing for all', () => {
		expect(groupParam('all')).toBeNull();
		expect(groupParam('none')).toBe('none');
		expect(groupParam('a')).toBe('a');
	});
});

describe('openItems', () => {
	const items = [item('1', null), item('2', 'a'), item('3', 'b')];

	it('S17-UI-3 leaves out the items of collapsed sections', () => {
		const s = buildSections(items, groups, 'all');
		expect(openItems(s, new Set(['a', 'none']), true).map((x) => x.id)).toEqual(['3']);
	});

	it('S17-UI-3 covers every item without groups, whatever was collapsed before', () => {
		const s = buildSections(items, [], 'all');
		expect(openItems(s, new Set(['none']), false).map((x) => x.id)).toEqual(['1', '2', '3']);
	});
});

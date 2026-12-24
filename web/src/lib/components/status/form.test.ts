import { describe, expect, it } from 'vitest';
import type { StatusItem } from '#lib/api/types/status.js';
import { blockOf, emptyPage, moved, pagePath, shownName, toDraft, validate } from './form.js';

const site: StatusItem = { kind: 'site', id: 's', name: 'api', public_name: '', metrics: [] };
const page = (extra: object) => ({
	...emptyPage('UTC', 'en'),
	title: 'Status',
	slug: 'status',
	...extra
});

describe('validate', () => {
	it('S21-PG-1 wants a name in the address and refuses a wrong one', () => {
		expect(validate(page({}))).toEqual({});
		expect(validate(page({ slug: ' ' }))).toEqual({ slug: 'required' });
		expect(validate(page({ slug: ' acme-status ' }))).toEqual({});
		for (const slug of ['ab', 'Acme', '-acme', 'a b c'])
			expect(validate(page({ slug }))).toEqual({ slug: 'slug' });
		expect(validate(page({ title: ' ' }))).toEqual({ title: 'required' });
	});

	it('S21-BLK-1 wants a block on a page that is on', () => {
		expect(validate(page({ enabled: true }))).toEqual({ items: 'no_blocks' });
		expect(validate(page({ enabled: true, items: [site] }))).toEqual({});
	});

	it('S21-BLK-4 wants a value to show of a server', () => {
		const server = blockOf({ kind: 'server', id: 'h', name: 'web-1' });
		expect(server.metrics).toEqual(['cpu', 'memory']);
		expect(validate(page({ items: [server] }))).toEqual({});
		expect(validate(page({ items: [{ ...server, metrics: [] }] }))).toEqual({
			items: 'no_metrics'
		});
	});
});

describe('pagePath', () => {
	it('S21-PG-1 puts the code before the name', () => {
		expect(pagePath({ code: '7k2mxq4wdn', slug: 'shop' })).toBe('/status/7k2mxq4wdn/shop');
	});
});

describe('blocks', () => {
	it('S21-BLK-2 shows the public name, else the own one', () => {
		expect(shownName(site)).toBe('api');
		expect(shownName({ ...site, public_name: ' Public API ' })).toBe('Public API');
	});

	it('moves a block by a step and stops at the ends', () => {
		expect(moved(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c']);
		expect(moved(['a', 'b', 'c'], 2, 1)).toEqual(['a', 'b', 'c']);
		expect(moved(['a', 'b', 'c'], 0, -1)).toEqual(['a', 'b', 'c']);
	});

	it('sends blocks without their own names and values in one order', () => {
		const server: StatusItem = {
			kind: 'server',
			id: 'h',
			name: 'web-1',
			public_name: ' Web ',
			metrics: ['disk', 'cpu']
		};
		expect(toDraft(page({ items: [server] })).items).toEqual([
			{ kind: 'server', id: 'h', public_name: 'Web', metrics: ['cpu', 'disk'] }
		]);
	});
});

import { describe, expect, it, vi } from 'vitest';
import { CloseGuard } from './closeGuard.svelte.js';
import { changed, follow } from './unsaved.js';

describe('changed', () => {
	const site = { name: '', url: 'https://', interval: 60, enabled: true, headers: [] as string[] };

	it.each([
		['the form as it opened', site, false],
		['a typed field', { ...site, name: 'Shop' }, true],
		['a changed number', { ...site, interval: 30 }, true],
		['a flipped switch', { ...site, enabled: false }, true],
		['an added list item', { ...site, headers: ['X-Token: 1'] }, true],
		['only spaces typed', { ...site, name: '   ' }, false],
		['spaces around the value it opened with', { ...site, url: ' https:// ' }, false]
	])('%s', (_name, current, want) => {
		expect(changed(site, current)).toBe(want);
	});

	it('treats an erased field as the empty value it opened with', () => {
		const opened = { duration: undefined, count: null, note: '' };
		expect(changed(opened, { duration: null, count: '', note: undefined })).toBe(false);
		expect(changed(opened, { duration: 0, count: null, note: '' })).toBe(true);
	});

	it('treats a missing key as an empty one', () => {
		expect(changed({ a: 'x' }, { a: 'x', b: '' })).toBe(false);
		expect(changed({ a: 'x' }, { a: 'x', b: 'y' })).toBe(true);
	});

	it('compares nested objects and list order', () => {
		const opened = { cfg: { ports: [80, 443], docker: false } };
		expect(changed(opened, { cfg: { ports: [80, 443], docker: false } })).toBe(false);
		expect(changed(opened, { cfg: { ports: [443, 80], docker: false } })).toBe(true);
		expect(changed(opened, { cfg: { ports: [80], docker: false } })).toBe(true);
		expect(changed(opened, { cfg: { ports: [80, 443], docker: true } })).toBe(true);
	});

	it('compares values of different types as changed', () => {
		expect(changed(5, '5')).toBe(true);
		expect(changed([], {})).toBe(true);
	});
});

describe('CloseGuard', () => {
	function guard(dirty: boolean) {
		const setOpen = vi.fn();
		return { g: new CloseGuard(() => dirty, setOpen), setOpen };
	}

	it('closes a form without unsaved input at once', () => {
		const { g, setOpen } = guard(false);
		g.request();
		expect(setOpen).toHaveBeenCalledWith(false);
		expect(g.asking).toBe(false);
	});

	it('asks before a form with unsaved input closes', () => {
		const { g, setOpen } = guard(true);
		g.set(false);
		expect(setOpen).not.toHaveBeenCalled();
		expect(g.asking).toBe(true);
	});

	it('closes and drops the input on "Close"', () => {
		const { g, setOpen } = guard(true);
		g.request();
		g.discard();
		expect(setOpen).toHaveBeenCalledWith(false);
		expect(g.asking).toBe(false);
	});

	it('opens without asking', () => {
		const { g, setOpen } = guard(true);
		g.set(true);
		expect(setOpen).toHaveBeenCalledWith(true);
		expect(g.asking).toBe(false);
	});
});

describe('follow', () => {
	const was = { name: 'web-1', interval_s: 10, tags: ['prod'] };

	it('S0-APP-7 takes a change made elsewhere into the fields nobody touched', () => {
		const now = { name: 'web-1', interval_s: 60, tags: ['prod', 'eu'] };
		expect(follow({ ...was, name: 'web-2' }, was, now)).toEqual({
			name: 'web-2',
			interval_s: 60,
			tags: ['prod', 'eu']
		});
	});

	it('S0-APP-7 keeps what the user typed over a change of the same field', () => {
		expect(follow({ ...was, interval_s: 30 }, was, { ...was, interval_s: 60 })).toEqual({
			name: 'web-1',
			interval_s: 30,
			tags: ['prod']
		});
	});
});

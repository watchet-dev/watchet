import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProjectSparks } from './projectSparks.svelte.js';

const hist = (n: number) => ({ step_s: 3600, ts_ms: [0], n: [n] });
const answer = (status: number, body: unknown) =>
	vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status })));
const list = [
	{ id: 'busy', last_event_ms: 5 },
	{ id: 'never', last_event_ms: null },
	{ id: 'old', last_event_ms: 1 }
];

afterEach(() => vi.unstubAllGlobals());

describe('ProjectSparks', () => {
	it('S4-API-17 asks once for every project that ever had an event', async () => {
		const fetch = answer(200, { busy: hist(3), old: hist(0) });
		vi.stubGlobal('fetch', fetch);
		const sparks = new ProjectSparks('acme');
		await sparks.load(list, new AbortController().signal);
		expect(fetch).toHaveBeenCalledTimes(1);
		expect(fetch).toHaveBeenCalledWith(
			'/api/watchet/w/acme/errors/projects/histogram?ids=busy%2Cold',
			expect.anything()
		);
		expect(sparks.hist).toEqual({ busy: hist(3), old: hist(0) });
	});

	it('S4-API-17 sends no request for projects without events', async () => {
		const fetch = answer(200, {});
		vi.stubGlobal('fetch', fetch);
		await new ProjectSparks('acme').load([list[1]], new AbortController().signal);
		expect(fetch).not.toHaveBeenCalled();
	});

	it('S4-API-17 keeps the loaded sparklines when a later request fails', async () => {
		const sparks = new ProjectSparks('acme');
		vi.stubGlobal('fetch', answer(200, { busy: hist(3) }));
		await sparks.load(list, new AbortController().signal);
		vi.stubGlobal('fetch', answer(500, { code: 'internal', message: 'x' }));
		await sparks.load(list, new AbortController().signal);
		expect(sparks.failed).toBe(true);
		expect(sparks.hist).toEqual({ busy: hist(3) });
		vi.stubGlobal('fetch', answer(200, { busy: hist(4) }));
		await sparks.load(list, new AbortController().signal);
		expect(sparks.failed).toBe(false);
		expect(sparks.hist).toEqual({ busy: hist(4) });
	});
});

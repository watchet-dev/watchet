import { expect, it } from 'vitest';
import { pollEvery, updateState } from './update.js';
it('S7-UI-1 limits updates to newer releases and permitted members', () => {
	expect(updateState('1.9.0', '1.10.0', true).action).toBe(true);
	expect(updateState('1.9.0', '1.10.0', false).action).toBe(false);
	expect(updateState('1.10.0', '1.9.0', true).available).toBe(false);
	expect(updateState('dev', '1.9.0', true).available).toBe(false);
	expect(updateState('1.0.0', '1.9.0', true, 'acked', { phase: 'verifying' })).toMatchObject({
		action: false,
		phase: 'verifying'
	});
});
it.each([
	['0.1.0-5-gabc123', '0.2.0', true],
	['v0.1.0-5-gabc123', 'v0.2.0', true],
	['0.1.0-5-gabc123', '0.1.0', false],
	['0.1.0', '0.2.0-1-gabc123', false],
	['main', '0.2.0', false]
])('S7-UPD-1 S7-UI-1 offers %s an update to %s: %s', (current, release, want) => {
	expect(updateState(current, release, true).action).toBe(want);
});
it.each([
	['acked', 3_000],
	['pending', 3_000],
	['done', 30_000],
	[undefined, 30_000]
] as const)('S7-UI-1 polls commands while an update is %s every %i ms', (state, want) => {
	expect(pollEvery(state)).toBe(want);
});
it('S7-UI-1 stops offering a release the agent just updated to', () => {
	// The server's own version refreshes later than the command list.
	expect(updateState('1.0.0', '2.0.0', true, 'done', { version: '2.0.0' })).toMatchObject({
		available: false,
		action: false
	});
	expect(updateState('1.0.0', '3.0.0', true, 'done', { version: '2.0.0' }).action).toBe(true);
});
// Disabled hubs advertise no release.
it('S7-UI-1 hides disabled updates and maps terminal results', () => {
	expect(updateState('1.0.0', '', true)).toMatchObject({ action: false, available: false });
	for (const state of ['done', 'failed'] as const) {
		expect(updateState('1.0.0', '2.0.0', true, state, { phase: 'restarting' }).phase).toBe(state);
	}
});

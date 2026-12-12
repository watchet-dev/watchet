import { expect, it } from 'vitest';
import { updateState } from './update.js';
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
// Disabled hubs advertise no release.
it('S7-UI-1 hides disabled updates and maps terminal results', () => {
	expect(updateState('1.0.0', '', true)).toMatchObject({ action: false, available: false });
	for (const state of ['done', 'failed'] as const) {
		expect(updateState('1.0.0', '2.0.0', true, state, { phase: 'restarting' }).phase).toBe(state);
	}
});

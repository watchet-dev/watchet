import { describe, expect, it } from 'vitest';
import { commandsPath } from './commands.js';

describe('commandsPath', () => {
	it('S1-API-13 lists every command of the server without a filter', () => {
		expect(commandsPath('acme', 'srv 1', {})).toBe('/w/acme/servers/srv%201/commands');
	});

	it('S1-API-13 puts the state and name filters into the query', () => {
		expect(commandsPath('acme', 's1', { state: 'failed' })).toBe(
			'/w/acme/servers/s1/commands?state=failed'
		);
		expect(commandsPath('acme', 's1', { name: 'agent.update' })).toBe(
			'/w/acme/servers/s1/commands?name=agent.update'
		);
		expect(commandsPath('acme', 's1', { state: '', name: '' })).toBe('/w/acme/servers/s1/commands');
	});
});

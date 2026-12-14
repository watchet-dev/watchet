import { describe, expect, it } from 'vitest';
import { alertsPath } from './scope.js';

describe('alertsPath', () => {
	it('puts a workspace route under its slug', () => {
		expect(alertsPath('acme', '/channels/c1/test')).toBe('/w/acme/channels/c1/test');
	});

	it('puts the hub scope under /hub', () => {
		expect(alertsPath(null, '/alert-rules')).toBe('/hub/alert-rules');
	});
});

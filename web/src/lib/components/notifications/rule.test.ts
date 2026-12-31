import { describe, expect, it } from 'vitest';
import type { Rule } from '#lib/api/types/notifications.js';
import { hasThreshold } from './kinds.js';
import { draftOfRule, validateRule } from './rule.js';

const rule = (patch: Partial<Rule>): Rule => ({
	id: 'r1',
	name: 'cpu',
	kind: 'cpu',
	target_type: 'server',
	target_id: '',
	threshold: 90,
	duration_s: 300,
	repeat_s: 0,
	enabled: true,
	global: true,
	mandatory: false,
	channel_ids: [],
	created: 1,
	updated: 1,
	...patch
});

describe('validateRule', () => {
	it('S1-API-5 accepts a stored rule as it is', () => {
		expect(validateRule('cpu', draftOfRule(rule({})))).toEqual({});
		const down = rule({ kind: 'server_offline', threshold: 0, duration_s: 0 });
		expect(validateRule('server_offline', draftOfRule(down))).toEqual({});
	});

	it('S1-API-5 refuses an empty threshold or duration instead of sending 0', () => {
		const d = { ...draftOfRule(rule({})), threshold: '', duration_min: ' ' };
		expect(Object.keys(validateRule('cpu', d))).toEqual(['threshold', 'duration_s']);
		expect(Object.keys(validateRule('server_offline', d))).toEqual(['duration_s']);
	});

	it.each([
		['cpu', '0', false],
		['cpu', '-5', false],
		['cpu', '0.5', true],
		['cpu', '100', true],
		['cpu', '101', false],
		['load', '0', false],
		['load', '150', true],
		['cpu_temp', '0', false],
		['disk_temp', '105', true]
	])('S1-API-5 takes for %s the threshold %s: %s', (kind, threshold, ok) => {
		const e = validateRule(kind, { ...draftOfRule(rule({ kind })), threshold });
		expect(e.threshold === undefined).toBe(ok);
	});
});

describe('warning days of a certificate', () => {
	it.each([
		['0', true],
		['30', true],
		['365', true],
		['366', false],
		['1.5', false],
		['-1', false]
	])('S23-WRN-2 an override takes %s: %s', (threshold, ok) => {
		const e = validateRule('ssl_expiry', {
			...draftOfRule(rule({ kind: 'ssl_expiry' })),
			threshold
		});
		expect(e.threshold === undefined).toBe(ok);
	});
});

describe('hasThreshold', () => {
	it('S1-API-5 depends on the kind, so a stored 0 can be repaired', () => {
		expect(['cpu', 'mem', 'swap', 'disk', 'load', 'cpu_temp'].every(hasThreshold)).toBe(true);
		expect(['server_offline', 'container_down', 'site_down'].some(hasThreshold)).toBe(false);
	});
});

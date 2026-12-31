import { describe, expect, it } from 'vitest';
import type { Rule } from '#lib/api/types/notifications.js';
import { spikeRuleBody, spikeRules } from './spikeRule.js';

const rule = (r: Partial<Rule>): Rule => ({
	id: 'r',
	name: 'Rule',
	kind: 'error_spike',
	target_type: 'error_project',
	target_id: '',
	threshold: 0,
	duration_s: 0,
	repeat_s: 0,
	enabled: false,
	global: r.target_id === undefined,
	mandatory: false,
	channel_ids: [],
	created: 1,
	updated: 1,
	...r
});

describe('spikeRules', () => {
	it("follows the workspace's rule until the project has its own", () => {
		const global = rule({ enabled: true });
		const other = rule({ target_id: 'other', enabled: true });
		const own = rule({ target_id: 'shop', enabled: false });
		expect(spikeRules([], 'shop').on).toBe(false);
		expect(spikeRules([global, other], 'shop')).toEqual({ own: undefined, global, on: true });
		expect(spikeRules([global, other, own], 'shop')).toEqual({ own, global, on: false });
	});

	it('ignores rules of other kinds', () => {
		const regression = rule({ kind: 'error_regression', target_id: 'shop', enabled: true });
		expect(spikeRules([regression], 'shop').on).toBe(false);
	});
});

describe('spikeRuleBody', () => {
	it("keeps the channels and the repeat of the workspace's rule", () => {
		const global = rule({ repeat_s: 3600, channel_ids: ['ops'] });
		expect(spikeRuleBody(global, 'shop', 'Error spike · Shop', true)).toEqual({
			name: 'Error spike · Shop',
			kind: 'error_spike',
			target_type: 'error_project',
			target_id: 'shop',
			threshold: 0,
			duration_s: 0,
			repeat_s: 3600,
			channel_ids: ['ops'],
			enabled: true
		});
	});

	it('cuts a name the hub would refuse', () => {
		const name = `Error spike · ${'я'.repeat(80)}`;
		expect([...spikeRuleBody(undefined, 'shop', name, true).name]).toHaveLength(80);
	});
});

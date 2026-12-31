import { describe, expect, it } from 'vitest';
import type { Condition } from '#lib/api/types/sites.js';
import {
	conditionDrafts,
	conditionRow,
	conditionText,
	reasonText,
	rowError,
	validateConditions,
	withoutRow,
	withSource
} from './conditions.js';

const row = (c: Partial<Condition>) => conditionRow(c);

describe('conditions of the site form', () => {
	it('S23-VAL-1 sends no name for the body and no value for "exists"', () => {
		const rows = [
			row({ name: ' data.status ', value: ' ok ' }),
			row({ source: 'header', name: 'X-Ready', op: 'exists', value: 'left over' }),
			row({ source: 'body', name: 'left over', op: 'contains', value: 'Shop' })
		];
		expect(conditionDrafts(rows)).toEqual([
			{ source: 'json', name: 'data.status', op: 'equals', value: ' ok ' },
			{ source: 'header', name: 'X-Ready', op: 'exists', value: '' },
			{ source: 'body', name: '', op: 'contains', value: 'Shop' }
		]);
	});

	it('S23-VAL-1 changes the comparison only when the other part does not have it', () => {
		expect(withSource(row({ op: 'contains' }), 'body').op).toBe('contains');
		expect(withSource(row({ op: 'greater' }), 'header').op).toBe('equals');
		expect(withSource(row({ op: 'equals' }), 'body').op).toBe('contains');
	});

	it.each<[string, Partial<Condition>, boolean, Record<string, string>]>([
		['a whole condition', { name: 'a', value: 'b' }, false, {}],
		['an empty text to compare with', { name: 'a' }, false, {}],
		['no path', { value: 'b' }, false, { 'conditions.0.name': 'condition_name' }],
		[
			'nothing to look for',
			{ name: 'a', op: 'contains' },
			false,
			{ 'conditions.0.value': 'required' }
		],
		[
			'an empty header value',
			{ source: 'header', name: 'A' },
			false,
			{ 'conditions.0.value': 'required' }
		],
		[
			'no number',
			{ name: 'a', op: 'less', value: '1,5' },
			false,
			{ 'conditions.0.value': 'number' }
		],
		['a number', { name: 'a', op: 'less', value: ' -1.5e3 ' }, false, {}],
		['a JSON field of HEAD', { name: 'a', op: 'exists' }, true, { 'conditions.0.source': 'head' }],
		['a header of HEAD', { source: 'header', name: 'A', op: 'exists' }, true, {}]
	])('S23-VAL-3 S23-VAL-4 checks %s', (_, c, head, want) => {
		expect(validateConditions([row(c)], head)).toEqual(want);
	});

	it('S23-UI-1 finds the error of a row by its number', () => {
		const errors = { 'conditions.1.value': 'Required.', 'conditions.10.name': 'Other' };
		expect([0, 1].map((i) => rowError(errors, i))).toEqual([undefined, 'Required.']);
	});

	it('S23-UI-1 keeps an error under its row when another one is removed', () => {
		const errors = {
			url: 'Bad',
			'conditions.0.name': 'A',
			'conditions.1.value': 'B',
			'conditions.10.op': 'C'
		};
		expect(withoutRow(errors, 0)).toEqual({
			url: 'Bad',
			'conditions.0.value': 'B',
			'conditions.9.op': 'C'
		});
		expect(withoutRow(errors, 1)).toEqual({
			url: 'Bad',
			'conditions.0.name': 'A',
			'conditions.9.op': 'C'
		});
	});
});

describe('conditions in words', () => {
	it('S23-UI-2 names the part, the comparison and the value', () => {
		const c: Condition = { source: 'json', name: 'data.status', op: 'equals', value: 'ok' };
		expect(conditionText(c)).toBe('JSON field data.status equals “ok”');
		expect(conditionText({ ...c, op: 'exists', value: '' })).toBe('JSON field data.status exists');
	});

	it.each([
		[
			'condition 2 not met: json data.status equals',
			'Condition 2 is not met: expected that the JSON field data.status equals the set value'
		],
		[
			'condition 1 not met: json ["a b"].c not_exists',
			'Condition 1 is not met: expected that the JSON field ["a b"].c does not exist'
		],
		[
			'condition 3 not met: body not_contains',
			'Condition 3 is not met: expected that the body does not contain the set text'
		],
		['http: response is not JSON', 'The response is not JSON'],
		['status 503', 'status 503']
	])('S23-ERR-1 reads %s', (reason, want) => {
		expect(reasonText(reason)).toBe(want);
	});
});

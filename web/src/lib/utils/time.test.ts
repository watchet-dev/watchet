import { afterEach, describe, expect, it } from 'vitest';
import type { Me } from '#lib/api/types/core.js';
import { auth } from '#lib/stores/auth.svelte.js';
import { fromLocalInput, isHalfTyped, toLocalInput } from './time.js';

const utc = (iso: string) => Date.parse(`${iso}Z`);

describe('fromLocalInput and toLocalInput', () => {
	// Berlin goes to summer time on 2026-03-29 at 01:00 UTC and back on 2026-10-25 at 01:00 UTC;
	// New York on 2026-03-08 and 2026-11-01; Lord Howe Island moves its clocks by half an hour.
	it.each([
		['Europe/Berlin', '2026-12-06T14:00', '2026-12-06T13:00'],
		['Europe/Berlin', '2026-07-06T14:00', '2026-07-06T12:00'],
		['Europe/Berlin', '2026-03-29T01:59', '2026-03-29T00:59'],
		['Europe/Berlin', '2026-03-29T03:00', '2026-03-29T01:00'],
		['Europe/Berlin', '2026-03-29T12:00', '2026-03-29T10:00'],
		['Europe/Berlin', '2026-10-25T01:59', '2026-10-24T23:59'],
		['Europe/Berlin', '2026-10-25T03:00', '2026-10-25T02:00'],
		['Europe/Berlin', '2026-10-25T12:00', '2026-10-25T11:00'],
		['America/New_York', '2026-03-08T03:30', '2026-03-08T07:30'],
		['America/New_York', '2026-11-01T02:30', '2026-11-01T07:30'],
		['Australia/Lord_Howe', '2026-10-04T02:30', '2026-10-03T15:30'],
		['Asia/Kolkata', '2027-01-01T00:10', '2026-12-31T18:40'],
		['Pacific/Auckland', '2026-12-31T00:00', '2026-12-30T11:00'],
		['UTC', '2026-12-31T23:59', '2026-12-31T23:59']
	])('S0-APP-6 in %s reads %s as %s UTC, and writes it back', (tz, local, at) => {
		expect(fromLocalInput(local, null, tz)).toBe(utc(at));
		expect(toLocalInput(utc(at), tz)).toBe(local);
	});

	it('S0-APP-6 takes the first pass of an hour that comes twice', () => {
		expect(fromLocalInput('2026-10-25T02:30', null, 'Europe/Berlin')).toBe(utc('2026-10-25T00:30'));
	});

	it('S0-APP-6 moves a skipped time on by the hour', () => {
		expect(fromLocalInput('2026-03-29T02:30', null, 'Europe/Berlin')).toBe(utc('2026-03-29T01:30'));
	});

	it('S0-APP-6 gives an untouched input its own time back, the second pass and the seconds too', () => {
		const second = utc('2026-10-25T01:30:42');
		const shown = toLocalInput(second, 'Europe/Berlin');
		expect(shown).toBe('2026-10-25T02:30');
		expect(fromLocalInput(shown, second, 'Europe/Berlin')).toBe(second);
		expect(fromLocalInput('2026-10-25T02:31', second, 'Europe/Berlin')).toBe(
			utc('2026-10-25T00:31')
		);
	});

	it.each(['', 'x', '12026-12-06T14:00'])('S0-APP-6 reads %j as no time', (value) => {
		expect(fromLocalInput(value, null, 'Europe/Berlin')).toBeNull();
	});
});

describe('isHalfTyped', () => {
	const input = (badInput: boolean) => ({ validity: { badInput } }) as HTMLInputElement;

	it.each([
		['an empty input', input(false), '', false],
		['a whole time', input(false), '2026-12-06T14:00', false],
		['no input on the page', null, '', false],
		['a part of a time', input(true), '', true],
		['a year of five digits', input(false), '12026-12-06T14:00', true]
	])('S0-APP-6 tells %s', (_name, el, value, half) => {
		expect(isHalfTyped(el, value)).toBe(half);
	});
});

describe('the zone of the account', () => {
	afterEach(() => (auth.me = null));

	it('S0-APP-6 is the default, whatever the zone of the browser', () => {
		auth.me = { user: { tz: 'Asia/Tokyo' } } as Me;
		expect(fromLocalInput('2026-12-06T14:00')).toBe(utc('2026-12-06T05:00'));
		expect(toLocalInput(utc('2026-12-06T05:00'))).toBe('2026-12-06T14:00');
	});
});

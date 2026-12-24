import { describe, expect, it } from 'vitest';
import { matchZones, zoneNames } from './zones.js';

const zones = [
	'UTC',
	'America/New_York',
	'America/Toronto',
	'Asia/Calcutta',
	'Asia/Tokyo',
	'Europe/Kiev'
];

describe('zoneNames', () => {
	it('offers UTC, which the browser list leaves out, once and first', () => {
		const names = zoneNames();
		expect(names[0]).toBe('UTC');
		expect(names.filter((z) => z === 'UTC')).toHaveLength(1);
		expect(names).toContain('Europe/Moscow');
	});

	it('keeps a stored zone the browser does not list', () => {
		expect(zoneNames('Mars/Olympus')).toContain('Mars/Olympus');
	});
});

describe('matchZones', () => {
	it('returns every zone for an empty query', () => {
		expect(matchZones(zones, '  ')).toEqual(zones);
	});

	it('puts cities that start with the query first', () => {
		expect(matchZones(zones, 't')).toEqual([
			'America/Toronto',
			'Asia/Tokyo',
			'UTC',
			'Asia/Calcutta'
		]);
	});

	it('reads a space as the underscore or slash of a name, in any case', () => {
		expect(matchZones(zones, 'new york')).toEqual(['America/New_York']);
		expect(matchZones(zones, 'ASIA tok')).toEqual(['Asia/Tokyo']);
	});

	it('finds a zone the browser lists under its other name', () => {
		expect(matchZones(zones, 'Kolkata')).toEqual(['Asia/Calcutta']);
		expect(matchZones(zones, 'Europe/Kyiv')).toEqual(['Europe/Kiev']);
	});

	it('returns nothing for an unknown name', () => {
		expect(matchZones(zones, 'zzz')).toEqual([]);
	});
});

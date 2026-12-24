// The IANA time zones a field offers, and the search over them.

/** Zone names as people type them: lower case, spaces for `_` and `/`. */
const plain = (name: string) =>
	name
		.toLowerCase()
		.replace(/[_/\s]+/g, ' ')
		.trim();
const city = (zone: string) => plain(zone.slice(zone.lastIndexOf('/') + 1));

/** The browser's zones with UTC, which its list leaves out, and `current`, which it may not list. */
export function zoneNames(current = ''): string[] {
	const names = ['UTC', current, ...Intl.supportedValuesOf('timeZone')];
	return [...new Set(names.filter(Boolean))];
}

/** The name the browser keeps a zone under ("Asia/Calcutta" for "Asia/Kolkata"), or null. */
function listedName(zone: string): string | null {
	try {
		return new Intl.DateTimeFormat('en', { timeZone: zone }).resolvedOptions().timeZone;
	} catch {
		return null;
	}
}

/** The zones holding every word of `query`, cities that start with it first. */
export function matchZones(zones: string[], query: string): string[] {
	const q = plain(query);
	if (!q) return zones;
	const words = q.split(' ');
	const hits = zones.filter((z) => words.every((w) => plain(z).includes(w)));
	if (hits.length) {
		const starts = (z: string) => city(z).startsWith(q);
		return [...hits.filter(starts), ...hits.filter((z) => !starts(z))];
	}
	// Browsers list some cities under an older name: try the query as a zone, then as a city of each region.
	const name = query.trim().replace(/\s+/g, '_');
	const regions = new Set(zones.filter((z) => z.includes('/')).map((z) => z.split('/')[0]));
	const other = [name, ...[...regions].map((r) => `${r}/${name}`)].map(listedName);
	return zones.filter((z) => other.includes(z));
}

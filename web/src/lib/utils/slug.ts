// The default workspace slug for a name, as the hub derives it (internal/hub/workspaces/slug.go):
// lowercase a-z and 0-9, runs of anything else become one dash, at most 40 characters. A result
// shorter than 2 characters is empty, so the person types a slug.

/** One ASCII letter or digit after lowercasing. */
const SLUG_CHAR = /^[a-z0-9]$/;

export function deriveSlug(name: string): string {
	let slug = '';
	let gap = false;
	for (const raw of name) {
		const ch = raw >= 'A' && raw <= 'Z' ? raw.toLowerCase() : raw;
		if (!SLUG_CHAR.test(ch)) {
			gap = slug.length !== 0;
			continue;
		}
		if (slug.length === 40 || (gap && slug.length === 39)) break;
		if (gap) slug += '-';
		slug += ch;
		gap = false;
	}
	return slug.length < 2 ? '' : slug;
}

// Where the invite page lands after a new-workspace accept (S6-INV-3).

type Memberships = { workspace: { slug: string } }[];

/**
 * The slug of the workspace the accept created: the membership `after` has and `before` lacks. The hub picks
 * the slug when the form left it empty, and stores a typed one normalized, so the typed slug is only the
 * fallback (a repeated accept adds no membership); '' sends the caller home.
 */
export function landingSlug(before: Memberships, after: Memberships, submitted: string): string {
	const known = new Set(before.map((m) => m.workspace.slug));
	return after.find((m) => !known.has(m.workspace.slug))?.workspace.slug ?? submitted;
}

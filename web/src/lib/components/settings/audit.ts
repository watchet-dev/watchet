// Audit log helpers (S0-AUD-1): action filter values and a one-line view of `meta`.

/** Prefixes offered in the filter; the hub also accepts any exact action name. */
export const ACTION_PREFIXES = ['member.', 'invite.', 'workspace.'];

/** "from: developer · to: observer"; nested values as compact JSON. */
export function metaLine(meta: Record<string, unknown>): string {
	return Object.entries(meta)
		.map(([k, v]) => `${k}: ${typeof v === 'string' ? v : JSON.stringify(v)}`)
		.join(' · ');
}

/** Normalizes the filter input: trimmed, lower-case. */
export function actionFilter(input: string): string {
	return input.trim().toLowerCase();
}

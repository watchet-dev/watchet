// Event fields that have no fixed shape, as rows for the context panel.

/** The SDK's free-form `extra` (kept only when the project allows it): strings as is, the rest as JSON. */
export function extraRows(extra?: Record<string, unknown>): [string, string][] {
	return Object.entries(extra ?? {}).map(([k, v]) => [
		k,
		typeof v === 'string' ? v : JSON.stringify(v)
	]);
}

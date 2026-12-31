// Request ids that make a repeated send harmless.
/**
 * Request ids of one open form: the same draft sent again keeps its id, so the hub makes one object; a changed
 * draft gets a new one, so the hub does not answer with the object of the earlier send (S20-API-3, S0-HTTP-20).
 */
export function requestIds(): (draft: unknown) => string {
	let sent = '';
	let rid = '';
	return (draft) => {
		const body = JSON.stringify(draft);
		if (body !== sent) {
			sent = body;
			rid = Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) => n.toString(36)).join('-');
		}
		return rid;
	};
}

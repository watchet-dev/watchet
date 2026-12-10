// The invite token lives in the URL fragment (`/invite#wti_…`), so it never reaches a server log.
// It is kept in sessionStorage too: signing in or out on the way leaves `/invite` without the
// fragment, and `?next=` must not carry the token in a query string either.
const KEY = 'wt_invite';

/** The token from the fragment, else the one kept for this tab; '' when there is none. */
export function readToken(hash: string): string {
	const fromHash = (hash.startsWith('#') ? hash.slice(1) : hash).trim();
	try {
		if (fromHash) sessionStorage.setItem(KEY, fromHash);
		return fromHash || sessionStorage.getItem(KEY) || '';
	} catch {
		return fromHash;
	}
}

/** Forgets the kept token once the invite is accepted or no longer valid. */
export function forgetToken() {
	try {
		sessionStorage.removeItem(KEY);
	} catch {
		/* private mode */
	}
}

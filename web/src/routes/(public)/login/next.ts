// `?next=` after sign-in: a same-origin path only (no open redirect), never back to /login.
export function safeNext(next: string | null, origin: string): string {
	if (!next || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/\\')) return '/';
	try {
		const u = new URL(next, origin);
		if (u.origin !== origin || u.pathname.startsWith('/login')) return '/';
		return u.pathname + u.search + u.hash;
	} catch {
		return '/';
	}
}

function parse(raw: string): URL | null {
	try {
		return new URL(raw.trim());
	} catch {
		return null;
	}
}

const PRIVATE_IPV4 =
	/^(127|10)\.|^192\.168\.|^172\.(1[6-9]|2\d|3[01])\.|^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./;
const PRIVATE_IPV6 = /^\[(::1\]|f[cd])/;
const LOCAL_NAME = /\.(ts\.net|local|internal|home\.arpa)$/;

/** Whether a URL sends its secrets unencrypted over the internet: plain http to a host that is not local or private. */
export function isPlainPublic(raw: string): boolean {
	const url = parse(raw);
	if (url?.protocol !== 'http:' || !url.hostname) return false;
	const host = url.hostname;
	if (host.startsWith('[')) return !PRIVATE_IPV6.test(host);
	return host.includes('.') && !PRIVATE_IPV4.test(host) && !LOCAL_NAME.test(host);
}

const SECRET_NAME =
	/(^|[_-])(key|apikey|token|secret|password|passwd|pwd|auth|sig|signature)$|^accesstoken$/i;

/** Whether the query of an http(s) URL carries a filled parameter that looks like a secret by its name. */
export function hasQuerySecret(raw: string): boolean {
	const url = parse(raw);
	if (url?.protocol !== 'https:' && url?.protocol !== 'http:') return false;
	return [...url.searchParams].some(([name, value]) => value !== '' && SECRET_NAME.test(name));
}

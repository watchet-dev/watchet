// The add/edit site form: its state, defaults and the
// conversion to the API draft (docs/spec/impl/stage-2/03-api.md, "Writable site fields").
import type { KeywordMode, Site, SiteDraft, SiteMethod } from '#lib/api/types/sites.js';

export const INTERVALS = [30, 60, 120, 300, 600, 1800, 3600];
export const MASK = '••••';

export type HeaderRow = { id: number; name: string; value: string };

export type SiteForm = {
	url: string;
	name: string;
	method: SiteMethod;
	body: string;
	headers: HeaderRow[];
	interval_s: number;
	timeout_s: number;
	expected_status: string;
	keyword: string;
	keyword_mode: KeywordMode;
	follow_redirects: boolean;
	tls_skip_verify: boolean;
	check_ssl: boolean;
	check_domain: boolean;
	fail_threshold: number;
	latency_threshold_ms: number;
	/** Comma-separated. */
	tags: string;
	/** `datetime-local` value, empty = not muted. */
	muted_until: string;
};

let rowId = 0;
export const headerRow = (name = '', value = ''): HeaderRow => ({ id: ++rowId, name, value });

export function emptyForm(): SiteForm {
	return {
		url: '',
		name: '',
		method: 'GET',
		body: '',
		headers: [],
		interval_s: 60,
		timeout_s: 10,
		expected_status: '200-399',
		keyword: '',
		keyword_mode: 'contains',
		follow_redirects: true,
		tls_skip_verify: false,
		check_ssl: true,
		check_domain: true,
		fail_threshold: 2,
		latency_threshold_ms: 0,
		tags: '',
		muted_until: ''
	};
}

export function formFromSite(s: Site, now = Date.now()): SiteForm {
	return {
		url: s.url,
		name: s.name,
		method: s.method,
		body: s.body,
		headers: Object.entries(s.headers).map(([k, v]) => headerRow(k, v)),
		interval_s: s.interval_s,
		timeout_s: s.timeout_ms / 1000,
		expected_status: s.expected_status,
		keyword: s.keyword,
		keyword_mode: s.keyword_mode,
		follow_redirects: s.follow_redirects,
		tls_skip_verify: s.tls_skip_verify,
		check_ssl: s.check_ssl,
		check_domain: s.check_domain,
		fail_threshold: s.fail_threshold,
		latency_threshold_ms: s.latency_threshold_ms,
		tags: s.tags.join(', '),
		muted_until: s.muted_until_ms && s.muted_until_ms > now ? toLocalInput(s.muted_until_ms) : ''
	};
}

export const isHttps = (url: string) => HTTPS_URL.test(url.trim());

/** check_ssl is possible only for an https URL without tls_skip_verify (S2-VAL-5). */
export const canCheckSsl = (f: SiteForm) => isHttps(f.url) && !f.tls_skip_verify;

export function toDraft(f: SiteForm): SiteDraft {
	const headers: Record<string, string> = {};
	for (const h of f.headers) if (h.name.trim()) headers[h.name.trim()] = h.value;
	return {
		name: f.name.trim(),
		url: f.url.trim(),
		method: f.method,
		body: f.method === 'POST' ? f.body : '',
		headers,
		interval_s: f.interval_s,
		timeout_ms: Math.round(f.timeout_s * 1000),
		expected_status: f.expected_status.trim(),
		keyword: f.method === 'HEAD' ? '' : f.keyword,
		keyword_mode: f.keyword_mode,
		follow_redirects: f.follow_redirects,
		tls_skip_verify: f.tls_skip_verify,
		tags: f.tags
			.split(',')
			.map((x) => x.trim())
			.filter(Boolean),
		fail_threshold: f.fail_threshold,
		latency_threshold_ms: f.latency_threshold_ms,
		check_ssl: f.check_ssl && canCheckSsl(f),
		check_domain: f.check_domain,
		muted_until_ms: f.muted_until ? new Date(f.muted_until).getTime() : null
	};
}

/** S2-PRB-7: 1–10 comma-separated items, each NNN or NNN-NNN, 100 ≤ n ≤ 599, lo ≤ hi. */
export function validStatusSet(s: string): boolean {
	const items = s.split(',').map((x) => x.trim());
	if (s.length > 100 || items.length < 1 || items.length > 10) return false;
	return items.every((it) => {
		const m = STATUS_ITEM.exec(it);
		if (!m) return false;
		const lo = Number(m[1]);
		const hi = m[2] ? Number(m[2]) : lo;
		return lo >= 100 && hi <= 599 && lo <= hi;
	});
}

/** Client checks before sending; the hub validates everything again. Keys are API field names. */
export function validate(f: SiteForm): Record<string, string> {
	const e: Record<string, string> = {};
	if (!f.url.trim()) e.url = 'required';
	else if (!HTTP_URL.test(f.url.trim())) e.url = 'scheme';
	if (!validStatusSet(f.expected_status)) e.expected_status = 'status_set';
	if (!(f.timeout_s >= 1 && f.timeout_s <= 60)) e.timeout_ms = 'timeout_range';
	else if (f.timeout_s * 1000 >= f.interval_s * 1000) e.timeout_ms = 'timeout_interval';
	return e;
}

/** A unix ms time as a `datetime-local` value in the browser's zone. */
export function toLocalInput(ms: number): string {
	const d = new Date(ms - new Date(ms).getTimezoneOffset() * 60_000);
	return d.toISOString().slice(0, 16);
}

/** An item of the expected-status grammar: `NNN` or `NNN-NNN`. */
const STATUS_ITEM = /^(\d{3})(?:-(\d{3}))?$/;
/** An absolute http(s) URL. */
const HTTP_URL = /^https?:\/\/\S+$/i;
/** An https URL. */
const HTTPS_URL = /^https:\/\//i;

// The form of a status page: its state, what it sends and what it refuses before sending (S21-PG-1, S21-BLK-1).
import type { Lang } from '#lib/api/types/core.js';
import type {
	BlockKind,
	LoadMetric,
	StatusItem,
	StatusObject,
	StatusPage
} from '#lib/api/types/status.js';
import type { PageDraft } from './api.js';

export const KINDS: BlockKind[] = ['site', 'heartbeat', 'server', 'backup_job', 'error_project'];
export const METRICS: LoadMetric[] = ['cpu', 'memory', 'disk'];
const SLUG = /^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$/;

export type PageForm = PageDraft;

export const emptyPage = (time_zone: string, lang: Lang): PageForm => ({
	slug: '',
	title: '',
	intro: '',
	lang,
	time_zone,
	enabled: false,
	indexed: false,
	hide_incidents: false,
	items: []
});

export const formFromPage = (p: StatusPage): PageForm => ({
	slug: p.slug,
	title: p.title,
	intro: p.intro,
	lang: p.lang,
	time_zone: p.time_zone,
	enabled: p.enabled,
	indexed: p.indexed,
	hide_incidents: p.hide_incidents,
	items: p.items.map((i) => ({ ...i, metrics: [...i.metrics] }))
});

/** The address of a page: the code finds it, the name is for people (S21-PG-1). */
export const pagePath = (p: Pick<StatusPage, 'code' | 'slug'>) => `/status/${p.code}/${p.slug}`;

export const itemKey = (o: Pick<StatusItem, 'kind' | 'id'>) => `${o.kind}:${o.id}`;

/** What visitors read: the public name, else the object's own one. */
export const shownName = (i: StatusItem) => i.public_name.trim() || i.name || '';

export const blockOf = (o: StatusObject): StatusItem => ({
	...o,
	public_name: '',
	metrics: o.kind === 'server' ? ['cpu', 'memory'] : []
});

/** The list with one block moved by a step; the same list at its ends. */
export function moved<T>(items: T[], from: number, step: 1 | -1): T[] {
	const to = from + step;
	if (to < 0 || to >= items.length) return items;
	const out = [...items];
	[out[from], out[to]] = [out[to], out[from]];
	return out;
}

export function toDraft(f: PageForm): PageDraft {
	return {
		...f,
		slug: f.slug.trim(),
		title: f.title.trim(),
		intro: f.intro.trim(),
		items: f.items.map(({ kind, id, public_name, metrics }) => ({
			kind,
			id,
			public_name: public_name.trim(),
			metrics: METRICS.filter((m) => metrics.includes(m))
		}))
	};
}

/** Field name to error code, with the codes of the hub. */
export function validate(f: PageForm): Record<string, string> {
	const errors: Record<string, string> = {};
	const slug = f.slug.trim();
	if (!f.title.trim()) errors.title = 'required';
	if (!slug) errors.slug = 'required';
	else if (!SLUG.test(slug)) errors.slug = 'slug';
	if (f.enabled && !f.items.length) errors.items = 'no_blocks';
	else if (f.items.some((i) => i.kind === 'server' && !i.metrics.length))
		errors.items = 'no_metrics';
	return errors;
}

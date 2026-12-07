// UI strings: English source with a Russian translation; no text outside the catalog
// (.agents/memory/architecture.md). Each area owns one file per language: en/<area>.ts and
// ru/<area>.ts, exporting a default flat object whose keys start with '<area>.'. Files are
// picked up automatically, so areas never edit a shared catalog.
//
//   t('sites.title')                    → "Sites"
//   t('sites.down_for', { min: 4 })     → "Down for 4 min"   (placeholders: {name})
//   plural forms: keys 'x.one' / 'x.few' / 'x.many' / 'x.other' → tn('x', n, { n })
import type { Lang } from '#lib/api/types/core.js';

type Catalog = Record<string, string>;
const load = (mods: Record<string, { default: Catalog }>) =>
	Object.values(mods).reduce<Catalog>((acc, m) => Object.assign(acc, m.default), {});

const catalogs: Record<Lang, Catalog> = {
	en: load(import.meta.glob<{ default: Catalog }>('./en/*.ts', { eager: true })),
	ru: load(import.meta.glob<{ default: Catalog }>('./ru/*.ts', { eager: true }))
};

const KEY = 'wt_lang';

class I18n {
	lang = $state<Lang>(read());
	set(lang: Lang) {
		this.lang = lang;
		try {
			localStorage.setItem(KEY, lang);
		} catch {
			/* private mode */
		}
		document.documentElement.lang = lang;
	}
}

function read(): Lang {
	try {
		const v = localStorage.getItem(KEY);
		if (v === 'en' || v === 'ru') return v;
	} catch {
		/* private mode */
	}
	return navigator.language.toLowerCase().startsWith('ru') ? 'ru' : 'en';
}

export const i18n = new I18n();

const fill = (s: string, p?: Record<string, string | number>) =>
	p ? s.replace(/\{(\w+)\}/g, (m, k: string) => (k in p ? String(p[k]) : m)) : s;

/** Translates a key; falls back to English, then to the key itself (visible in dev). */
export function t(key: string, params?: Record<string, string | number>): string {
	const s = catalogs[i18n.lang][key] ?? catalogs.en[key];
	if (s === undefined && import.meta.env.DEV) console.warn('i18n: missing key', key);
	return fill(s ?? key, params);
}

/** Whether a key exists in the current language or in English. */
export function has(key: string): boolean {
	return key in catalogs[i18n.lang] || key in catalogs.en;
}

/** Plural: picks `<key>.one|few|many|other` by Intl.PluralRules of the current language. */
export function tn(key: string, n: number, params?: Record<string, string | number>): string {
	const form = new Intl.PluralRules(i18n.lang).select(n);
	const k = `${key}.${form}`;
	const has = (c: Catalog) => k in c;
	return t(has(catalogs[i18n.lang]) || has(catalogs.en) ? k : `${key}.other`, { n, ...params });
}

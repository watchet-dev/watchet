// Sizes in binary units, as the mockups show them ("640 MiB", "1.8 GiB").
import { i18n } from '#lib/i18n/index.svelte.js';

const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];

/** 1932735283 → "1.8 GiB"; one decimal below 10 of a unit, none above; null → "—". */
export function formatBytes(n: number | null | undefined): string {
	if (n == null) return '—';
	let i = 0;
	let v = Math.abs(n);
	while (v >= 1024 && i < units.length - 1) {
		v /= 1024;
		i++;
	}
	const digits = i === 0 || v >= 10 ? 0 : 1;
	const s = new Intl.NumberFormat(i18n.lang, { maximumFractionDigits: digits }).format(v);
	return `${n < 0 ? '-' : ''}${s} ${units[i]}`;
}

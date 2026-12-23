// How a window reads in the lists.
import type { MaintenanceWindow } from '#lib/api/types/maintenance.js';
import { t } from '#lib/i18n/index.svelte.js';
import { formatDate, formatDateTime, formatTime } from '#lib/utils/time.js';

/** A local date of the hub (`YYYY-MM-DD…`) as the interface writes dates. */
const localDate = (iso: string) => formatDate(Date.parse(`${iso.slice(0, 10)}T00:00:00Z`), 'UTC');
/** A local start of the hub (`YYYY-MM-DDTHH:MM`) as the interface writes times. */
const localTime = (start: string) => formatTime(Date.parse(`${start}:00Z`), 'UTC');

export function lengthText(minutes: number): string {
	const h = Math.floor(minutes / 60);
	const m = minutes % 60;
	if (!h) return t('maintenance.length.minutes', { m });
	return m ? t('maintenance.length.both', { h, m }) : t('maintenance.length.hours', { h });
}

export function whenText(w: MaintenanceWindow): string {
	const time = localTime(w.start);
	const text = t(`maintenance.when.${w.repeat}`, {
		time,
		date: localDate(w.start),
		day: Number(w.start.slice(8, 10)),
		days: w.weekdays.map((d) => t(`maintenance.day.${d}`)).join(', ')
	});
	return w.until ? `${text}, ${t('maintenance.when.until', { date: localDate(w.until) })}` : text;
}

/** Up to three names, then how many more there are. */
export function coversText(all: boolean, items: { name?: string; id: string }[] = []): string {
	if (all) return t('maintenance.covers.all');
	if (!items.length) return t('maintenance.covers.none');
	const names = items.slice(0, 3).map((o) => o.name ?? o.id);
	const text = names.join(', ');
	return items.length > 3
		? `${text} ${t('maintenance.covers.more', { n: items.length - 3 })}`
		: text;
}

/** The end of a run: the time, with the date when it is not today. */
export const untilText = (ms: number, now = Date.now()) =>
	formatDate(ms) === formatDate(now) ? formatTime(ms) : formatDateTime(ms);

/** The next full hour in a zone as the value of a datetime-local input. */
export function nextHour(zone: string, now = Date.now()): string {
	const at = new Date(Math.ceil((now + 60_000) / 3_600_000) * 3_600_000);
	const parts = new Intl.DateTimeFormat('en-CA', {
		timeZone: zone,
		year: 'numeric',
		month: '2-digit',
		day: '2-digit',
		hour: '2-digit',
		minute: '2-digit',
		hourCycle: 'h23'
	}).formatToParts(at);
	const v = (type: string) => parts.find((p) => p.type === type)?.value ?? '00';
	return `${v('year')}-${v('month')}-${v('day')}T${v('hour')}:${v('minute')}`;
}

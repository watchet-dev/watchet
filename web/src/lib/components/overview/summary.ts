// Pure derivations of the dashboard summary: card states, headlines and the "last 24 hours" numbers.
import type {
	BackupsTile,
	ErrorsTile,
	ServersTile,
	SitesTile,
	SSLTile,
	Summary
} from '#lib/api/types/overview.js';
import type { Delivery } from '#lib/api/types/notifications.js';
import type { Tone } from '#lib/components/common/styles.js';

export type CardState = 'ok' | 'attention' | 'problem';

export const stateTone: Record<CardState, Tone> = {
	ok: 'success',
	attention: 'warning',
	problem: 'danger'
};

const sslBad = (ssl: SSLTile | null | undefined) => (ssl ? ssl.expired + ssl.invalid : 0);

/** An unreachable certificate is a warning (`ssl_unreachable`), not a problem like an invalid one. */
export function sitesState(s: SitesTile, ssl?: SSLTile | null): CardState | null {
	if (s.total === 0 && !ssl?.total) return null;
	if (s.down > 0 || sslBad(ssl) > 0) return 'problem';
	if (s.degraded > 0 || (ssl?.expiring ?? 0) > 0 || (ssl?.error ?? 0) > 0) return 'attention';
	return 'ok';
}

export function serversState(s: ServersTile): CardState | null {
	if (s.total === 0) return null;
	if (s.offline > 0) return 'problem';
	const hot = s.cards.some((c) => [c.cpu, c.mem_pct, c.disk_max_pct].some((v) => (v ?? 0) >= 90));
	return hot ? 'attention' : 'ok';
}

export function errorsState(e: ErrorsTile): CardState {
	return e.new_24h > 0 ? 'attention' : 'ok';
}

export function backupsState(b: BackupsTile): CardState | null {
	if (b.jobs === 0) return null;
	return b.failed + b.missed > 0 ? 'problem' : 'ok';
}

/** A metric is worth a color at 80 % (warning) and 90 % (danger). */
export const loadTone = (v: number | null): Tone | null =>
	v == null ? null : v >= 90 ? 'danger' : v >= 80 ? 'warning' : null;

const DAY = 86_400_000;

export type DayStats = {
	/** Deliveries of the last 24 h, newest first. */
	events: Delivery[];
	/** How many of `recent` are older than 24 h. */
	earlier: number;
	sent: number;
	failed: number;
	/** true when `recent` was cut at its limit inside the window, so the counts are a lower bound. */
	capped: boolean;
};

/** The summary carries the 20 newest deliveries; this is what of them fell in the last 24 h. */
export function daySum(recent: Delivery[], now: number, limit = 20): DayStats {
	const events = recent.filter((d) => now - d.created < DAY && d.event !== 'test');
	const inWindow = recent.filter((d) => now - d.created < DAY);
	return {
		events,
		earlier: recent.length - inWindow.length,
		sent: events.filter((d) => d.state === 'sent').length,
		failed: events.filter((d) => d.state === 'failed').length,
		capped: recent.length >= limit && inWindow.length === recent.length
	};
}

/** The parts of the summary the hub could not read in time: it answers null for them. */
export const unreadParts = (s: Summary) =>
	(['sites', 'heartbeats', 'ssl', 'servers', 'errors', 'backups'] as const).filter(
		(k) => s[k] === null
	);

/**
 * true while the workspace has nothing to watch yet (first-run checklist); a part that was not read may hold something.
 * Error projects and certificates come from `usage`: their parts count only unresolved issues and hosts switched on.
 */
export const isEmptyWorkspace = (s: Summary) =>
	!unreadParts(s).length &&
	!s.sites?.total &&
	!s.heartbeats?.total &&
	!s.servers?.total &&
	!s.backups?.jobs &&
	!s.usage.ssl_targets &&
	!s.usage.error_projects;

/** Morning / afternoon / evening greeting key for the local hour. */
export const greetingKey = (hour: number) =>
	hour < 5 ? 'evening' : hour < 12 ? 'morning' : hour < 18 ? 'afternoon' : 'evening';

/** The known metrics of a server card, in display order. */
export function serverMetrics(c: ServersTile['cards'][number]): { label: string; v: number }[] {
	const out: { label: string; v: number }[] = [];
	if (c.cpu != null) out.push({ label: 'cpu', v: c.cpu });
	if (c.mem_pct != null) out.push({ label: 'mem', v: c.mem_pct });
	if (c.disk_max_pct != null) out.push({ label: 'disk', v: c.disk_max_pct });
	return out;
}

export const severityTone = (s: string): Tone =>
	s === 'critical' ? 'danger' : s === 'warning' ? 'warning' : 'info';

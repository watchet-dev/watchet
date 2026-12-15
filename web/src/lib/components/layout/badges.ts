// Nav badges from the dashboard summary (stage-0 "Nav registry", badge = {count, tone}): Sites count
// down sites plus expired and invalid certificates, since /ssl is a tab of Sites (stage-2 UI
// registries); Servers count offline servers (stage-3 §7); Backups count failed and missed jobs
// (stage-5 §8). A module that is absent or failed in the summary gets no badge.
import type { Summary } from '#lib/api/types/overview.js';
import type { Tone } from '#lib/components/common/styles.js';

export type NavBadge = { count: number; tone: Tone };

export function navBadges(s: Summary): Record<string, NavBadge> {
	const counts: Record<string, number> = {
		sites: (s.sites?.down ?? 0) + (s.ssl ? s.ssl.expired + s.ssl.invalid : 0),
		servers: s.servers?.offline ?? 0,
		backups: s.backups ? s.backups.failed + s.backups.missed : 0
	};
	const out: Record<string, NavBadge> = {};
	for (const [id, count] of Object.entries(counts))
		if (count > 0) out[id] = { count, tone: 'danger' };
	return out;
}

/** Nav counts (docs/design/app.md "Formatting"): "7", "999", then "1.2k", rounded down. */
export const compactCount = (n: number): string =>
	n < 1000 ? String(n) : `${Math.floor(n / 100) / 10}k`;

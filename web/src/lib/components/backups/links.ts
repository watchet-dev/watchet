// The job page's URL state: `?tab=snapshots` opens Snapshots, `&snapshot=<id>` marks one of them.
import { ws } from '#lib/api/http.js';

export type JobTab = 'runs' | 'snapshots';

export const jobHref = (slug: string, jobId: string) =>
	ws(slug, `/backups/${encodeURIComponent(jobId)}`);

export const snapshotHref = (slug: string, jobId: string, snapshotId: string) =>
	`${jobHref(slug, jobId)}?${new URLSearchParams({ tab: 'snapshots', snapshot: snapshotId })}`;

export function jobView(q: Pick<URLSearchParams, 'get'>): {
	tab: JobTab;
	snapshot: string | null;
} {
	if (q.get('tab') !== 'snapshots') return { tab: 'runs', snapshot: null };
	return { tab: 'snapshots', snapshot: q.get('snapshot') || null };
}

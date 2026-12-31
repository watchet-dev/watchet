// Which report schedules a deletion leaves without a channel or a site (S21-SCH-6).
import type { ReportSchedule } from '#lib/api/types/reports.js';

export type Gone = { channel?: string; group?: string; sites?: string[] };

type SiteRef = { id: string; group_id: string | null };

const emptied = (ids: string[] | null, gone: string[]) =>
	!!ids?.length && ids.every((id) => gone.includes(id));

/** Whether the schedule covers sites and loses all of them; `all` are the sites of the workspace now. */
function loses(s: ReportSchedule, gone: string[], all: SiteRef[]): boolean {
	if (s.scope === 'chosen') return emptied(s.site_ids, gone);
	const covered = s.scope === 'group' ? all.filter((x) => x.group_id === s.group_id) : all;
	return emptied(
		covered.map((x) => x.id),
		gone
	);
}

/** The schedules that send now and would send nothing after the deletion. */
export function stoppedBy(
	schedules: ReportSchedule[],
	gone: Gone,
	all: SiteRef[] = []
): ReportSchedule[] {
	return schedules.filter(
		(s) =>
			!s.problem &&
			((!!gone.channel && emptied(s.channel_ids, [gone.channel])) ||
				(!!gone.group && s.scope === 'group' && s.group_id === gone.group) ||
				(!!gone.sites && loses(s, gone.sites, all)))
	);
}

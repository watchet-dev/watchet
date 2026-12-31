// Uptime reports and their schedules (docs/spec/impl/stage-21/00-status-pages.md, "Reports").
import type { Lang } from './core.js';

export type SiteSla = {
	id: string;
	name: string;
	uptime: number | null;
	down_s: number;
	maintenance_s: number;
	no_data_s: number;
	outages: number;
	avg_ms: number | null;
};

export type SlaReport = {
	from: string;
	to: string;
	time_zone: string;
	uptime: number | null;
	sites: SiteSla[];
};

export type ReportScope = 'all' | 'group' | 'chosen';

export type ReportSchedule = {
	id: string;
	name: string;
	scope: ReportScope;
	group_id: string | null;
	site_ids: string[] | null;
	period: 'week' | 'month';
	hour: number;
	time_zone: string;
	lang: Lang;
	form: 'full' | 'summary';
	channel_ids: string[];
	next_ms: number;
	/** What keeps the schedule from sending since its channels or sites were deleted. */
	problem: '' | 'no_channels' | 'no_sites';
	created: number;
	updated: number;
};

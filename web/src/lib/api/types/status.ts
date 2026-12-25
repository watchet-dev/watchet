// Status pages and incident messages (docs/spec/impl/stage-21/00-status-pages.md).
import type { Lang } from './core.js';

export type BlockKind = 'site' | 'heartbeat' | 'server' | 'backup_job' | 'error_project';
export type LoadMetric = 'cpu' | 'memory' | 'disk';

export type StatusItem = {
	kind: BlockKind;
	id: string;
	public_name: string;
	metrics: LoadMetric[];
	name?: string;
};

/** `auto`: the language of the visitor's browser. */
export type PageLang = Lang | 'auto';

export type StatusPage = {
	id: string;
	/** Made by the hub; another `slug` brings another code. The address is /status/<code>/<slug>. */
	code: string;
	slug: string;
	title: string;
	intro: string;
	lang: PageLang;
	time_zone: string;
	enabled: boolean;
	indexed: boolean;
	hide_incidents: boolean;
	items: StatusItem[];
	created: number;
	updated: number;
};

export type StatusObject = { kind: BlockKind; id: string; name: string };
/** `limit` is how many pages the workspace may have. */
export type StatusOverview = { items: StatusPage[]; objects: StatusObject[]; limit: number };

export type IncidentMessage = { id: string; text: string; created: number };

/** What a visitor of a page gets. */
export type PublicState = 'up' | 'degraded' | 'down' | 'paused' | 'unknown' | 'maintenance';
export type PublicDay = {
	day: string;
	uptime?: number;
	maintenance_s?: number;
	events?: number;
	backup?: 'ok' | 'failed';
};
export type PublicBlock = {
	kind: BlockKind;
	name: string;
	state?: PublicState;
	maintenance?: boolean;
	uptime?: number;
	days?: PublicDay[];
	load?: Partial<Record<LoadMetric, { ts_ms: number; value: number }[]>>;
};
export type PublicIncident = {
	object: string;
	state: 'down' | 'degraded';
	start_ms: number;
	end_ms: number | null;
	messages: { at_ms: number; text: string }[];
};
export type PublicMaintenance = {
	start_ms: number;
	end_ms: number;
	text: string;
	objects: string[];
};
export type PublicPage = {
	slug: string;
	title: string;
	intro: string;
	lang: PageLang;
	time_zone: string;
	state: PublicState;
	built_ms: number;
	blocks: PublicBlock[];
	/** Absent when the page hides them. */
	incidents?: PublicIncident[];
	maintenance: PublicMaintenance[];
};

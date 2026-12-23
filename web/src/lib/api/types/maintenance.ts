// Maintenance windows (Stage 20).
export type WindowRepeat = 'once' | 'daily' | 'weekly' | 'monthly';
/** Types a window can name; a run also names standalone certificate hosts. */
export type WindowObjectType = 'site' | 'server' | 'heartbeat' | 'group';
export type RunObjectType = Exclude<WindowObjectType, 'group'> | 'ssl';

export type WindowObject<T = WindowObjectType> = { type: T; id: string; name?: string };

export type MaintenanceWindow = {
	id: string;
	name: string;
	repeat: WindowRepeat;
	/** Local date and time in `time_zone`, `YYYY-MM-DDTHH:MM`. */
	start: string;
	time_zone: string;
	duration_min: number;
	/** 1 Monday to 7 Sunday, of a weekly window only. */
	weekdays: number[];
	until: string | null;
	all: boolean;
	items: WindowObject[];
	/** What visitors of status pages read about the window; '' leaves a plain default text. */
	public_text: string;
	next_start_ms: number | null;
	created: number;
	updated: number;
};

export type MaintenanceRun = {
	id: string;
	window_id: string;
	name: string;
	all: boolean;
	start_ms: number;
	end_ms: number;
	/** Only on running runs. */
	items?: WindowObject<RunObjectType>[];
};

export type MaintenanceOverview = { items: MaintenanceWindow[]; running: MaintenanceRun[] };

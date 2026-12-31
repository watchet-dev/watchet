// State of the issue page: the issue (polled), its stored events (at most 50, S4 "Rules"), the event
// on screen (`?event=`, latest by default) and the histogram (24 h, 7 or 30 days). When the polled event count grows
// past what the list was loaded with, `newEvents` drives the "new event" pill.
import { all, api, ApiError } from '#lib/api/http.js';
import { poll, type Resource } from '#lib/api/poll.svelte.js';
import type {
	EventDetail,
	EventItem,
	Histogram,
	Issue,
	IssuePatch,
	ProjectDetail
} from '#lib/api/types/errors.js';
import { HIST_PERIODS, bucketHist, type HistPeriod } from './hist.js';

export class IssueView {
	issue: Resource<Issue>;
	events = $state<EventItem[] | null>(null);
	eventsError = $state<ApiError | null>(null);
	detail = $state<EventDetail | null>(null);
	detailError = $state<ApiError | null>(null);
	hist = $state<Histogram | null>(null);
	period = $state<HistPeriod>('24h');
	project = $state<ProjectDetail | null>(null);
	/** Event count the event list on screen matches; 0 until the first issue answer. */
	#seen = $state(0);
	/** Event count the histogram was loaded at. */
	#histAt = 0;

	constructor(
		private base: string,
		private id: string
	) {
		this.issue = poll(async (signal) => {
			const i = await api.get<Issue>(`${base}/issues/${id}`, { signal });
			if (!this.#seen) this.#seen = i.event_count;
			if (this.#histAt && i.event_count > this.#histAt) void this.loadHist();
			return i;
		}, 15_000);
	}

	get path() {
		return `${this.base}/issues/${this.id}`;
	}

	get newEvents() {
		const n = this.issue.data?.event_count ?? 0;
		return this.events && this.#seen ? Math.max(0, n - this.#seen) : 0;
	}

	async loadEvents() {
		this.eventsError = null;
		try {
			this.events = await all<EventItem>(`${this.path}/events`);
			this.#seen = this.issue.data?.event_count ?? 0;
		} catch (e) {
			this.eventsError = toApi(e);
		}
	}

	#detailCtrl: AbortController | null = null;

	/** The answer for an event chosen before must not land under the newer one. */
	async loadDetail(eventId: string) {
		this.#detailCtrl?.abort();
		const { signal } = (this.#detailCtrl = new AbortController());
		this.detailError = null;
		try {
			const detail = await api.get<EventDetail>(`${this.path}/events/${eventId}`, {
				exact: true,
				signal
			});
			if (!signal.aborted) this.detail = detail;
		} catch (e) {
			if (!signal.aborted) this.detailError = toApi(e);
		}
	}

	/** Shows the histogram over another period; the old chart is dropped until the new one loads. */
	setPeriod(p: HistPeriod) {
		this.period = p;
		this.hist = null;
		void this.loadHist();
	}

	async loadHist() {
		const period = HIST_PERIODS.find((p) => p.key === this.period) ?? HIST_PERIODS[0];
		try {
			const count = this.issue.data?.event_count ?? 0;
			const h = await api.get<Histogram>(`${this.path}/histogram`, {
				query: { hours: period.hours }
			});
			// An answer for a period the user already left is dropped.
			if (period.key !== this.period) return;
			this.hist = bucketHist(h, period.perBar);
			this.#histAt = Math.max(count, 1);
		} catch {
			// The chart is secondary: it stays as it was and the next poll tries again.
		}
	}

	async loadProject(projectId: string) {
		try {
			this.project = await api.get<ProjectDetail>(`${this.base}/projects/${projectId}`);
		} catch {
			// Only the breadcrumb uses it; the page works without the name.
		}
	}

	async patch(body: IssuePatch) {
		this.issue.data = await api.patch<Issue>(this.path, body);
	}

	async remove() {
		await api.del(this.path);
	}
}

const toApi = (e: unknown) => (e instanceof ApiError ? e : new ApiError(0, 'network', String(e)));

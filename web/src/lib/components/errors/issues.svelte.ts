// State of the issue table: the first page is polled every 15 s and merged into the rows on screen
// (counters update in place, new issues wait behind the "N new issues — show" pill); "Load more"
// pages are appended and not polled.
import { api, ApiError, type Page } from '#lib/api/http.js';
import { poll, type Resource } from '#lib/api/poll.svelte.js';
import type { BulkAction, Issue } from '#lib/api/types/errors.js';
import { chunk } from '#lib/components/groups/bulk.js';
import { issueQuery, mergeIssues, type IssueFilters } from './logic.js';

export class IssueList {
	rows = $state<Issue[]>([]);
	newCount = $state(0);
	cursor = $state<string | null>(null);
	loadingMore = $state(false);
	moreError = $state<ApiError | null>(null);
	res: Resource<Page<Issue>>;
	/** The latest first page: its rows and where the page after it starts. */
	#fresh: Page<Issue> = { items: [], next_cursor: null };
	#first = true;

	constructor(
		private base: string,
		private filters: IssueFilters
	) {
		this.res = poll(async (signal) => {
			const p = await api.get<Page<Issue>>(`${base}/issues`, {
				query: issueQuery(filters),
				signal
			});
			this.#apply(p);
			return p;
		}, 15_000);
	}

	#apply(p: Page<Issue>) {
		this.#fresh = p;
		if (this.#first) {
			this.#first = false;
			this.show();
			return;
		}
		const m = mergeIssues(this.rows, p.items);
		this.rows = m.rows;
		this.newCount = m.newCount;
	}

	/** Replaces the rows with the latest first page; "Load more" goes on from its end, so no issue is skipped. */
	show() {
		this.rows = this.#fresh.items;
		this.cursor = this.#fresh.next_cursor;
		this.newCount = 0;
	}

	async more() {
		const from = this.cursor;
		if (!from) return;
		this.loadingMore = true;
		this.moreError = null;
		try {
			const p = await api.get<Page<Issue>>(`${this.base}/issues`, {
				query: { ...issueQuery(this.filters), cursor: from }
			});
			// The rows were replaced meanwhile: this page no longer follows them.
			if (this.cursor !== from) return;
			const ids = this.rows.map((i) => i.id);
			this.rows = [...this.rows, ...p.items.filter((i) => !ids.includes(i.id))];
			this.cursor = p.next_cursor;
		} catch (e) {
			this.moreError = e instanceof ApiError ? e : new ApiError(0, 'network', String(e));
		} finally {
			this.loadingMore = false;
		}
	}

	/** One request takes at most 100 ids (S4-VAL-5); a failed one still shows what the earlier ones did. */
	async bulk(ids: string[], action: BulkAction) {
		try {
			for (const part of chunk(ids))
				await api.post<{ updated: number }>(`${this.base}/issues/bulk`, { ids: part, action });
		} finally {
			this.#first = true;
			await this.res.refresh();
		}
	}
}

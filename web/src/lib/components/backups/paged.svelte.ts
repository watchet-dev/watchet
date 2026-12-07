// A newest-first list read page by page (stage-0 paging), with "Show more" and a reload of page one.
import { ApiError, api, type Page } from '#lib/api/http.js';

export class Paged<T> {
	items = $state<T[]>([]);
	error = $state<ApiError | null>(null);
	loading = $state(true);
	more = $state(false);
	#cursor: string | null = null;
	#ctrl: AbortController | null = null;

	constructor(
		private path: () => string,
		private limit = 50
	) {}

	async #load(cursor: string | null) {
		this.#ctrl?.abort();
		const ctrl = (this.#ctrl = new AbortController());
		this.loading = true;
		try {
			const p = await api.get<Page<T>>(this.path(), {
				query: { limit: this.limit, cursor },
				signal: ctrl.signal
			});
			this.items = cursor ? [...this.items, ...p.items] : p.items;
			this.#cursor = p.next_cursor;
			this.more = p.next_cursor != null;
			this.error = null;
		} catch (e) {
			if (ctrl.signal.aborted) return;
			this.error = e instanceof ApiError ? e : new ApiError(0, 'network', String(e));
		} finally {
			if (!ctrl.signal.aborted) this.loading = false;
		}
	}

	reload = () => this.#load(null);
	loadMore = () => this.#load(this.#cursor);
	stop = () => this.#ctrl?.abort();
}

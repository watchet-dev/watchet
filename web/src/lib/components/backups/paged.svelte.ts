// A newest-first list read page by page (stage-0 paging), with "Show more", a reload of page one
// and a refresh of page one that keeps the older pages.
import { ApiError, api, type Page } from '#lib/api/http.js';
import { mergeHead } from './head.js';

/** Page size of the short lists on a site or server page: incidents and commands. */
export const DETAIL_PAGE = 20;

export class Paged<T> {
	items = $state<T[]>([]);
	error = $state<ApiError | null>(null);
	loading = $state(true);
	more = $state(false);
	#cursor: string | null = null;
	#ctrl: AbortController | null = null;
	#head: AbortController | null = null;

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

	/**
	 * Reads page one again and puts it on top, keeping the older pages already shown (a polled
	 * list); `key` identifies an item. A page that does not reach them starts the list over.
	 */
	refresh = async (key: (x: T) => string | number) => {
		this.#head?.abort();
		const ctrl = (this.#head = new AbortController());
		try {
			const p = await api.get<Page<T>>(this.path(), {
				query: { limit: this.limit },
				signal: ctrl.signal
			});
			const m = mergeHead(this.items, p.items, key);
			if (!m.joined) {
				this.#ctrl?.abort();
				this.#cursor = p.next_cursor;
				this.more = p.next_cursor != null;
			}
			this.items = m.items;
			this.error = null;
		} catch (e) {
			if (ctrl.signal.aborted) return;
			this.error = e instanceof ApiError ? e : new ApiError(0, 'network', String(e));
		} finally {
			if (!ctrl.signal.aborted) this.loading = false;
		}
	};

	reload = () => {
		// A refresh still in flight read the list as it was before the reload.
		this.#head?.abort();
		return this.#load(null);
	};
	loadMore = () => this.#load(this.#cursor);
	stop = () => {
		this.#ctrl?.abort();
		this.#head?.abort();
	};
}

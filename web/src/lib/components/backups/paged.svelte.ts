// A newest-first list read page by page (stage-0 paging), with "Show more", a reload of page one
// and a refresh that keeps the older pages.
import { ApiError, api, type Page } from '#lib/api/http.js';
import { poll } from '#lib/api/poll.svelte.js';
import { mergeHead } from './head.js';

/** Page size of the short lists on a site or server page: incidents and commands. */
export const DETAIL_PAGE = 20;

type Key<T> = (x: T) => string | number;

export class Paged<T> {
	items = $state<T[]>([]);
	error = $state<ApiError | null>(null);
	loading = $state(true);
	more = $state(false);
	/** The rows belong to the filter that was set before; those of the new one are on their way. */
	stale = $state(false);
	/** Repeats what failed last: the list, "Show more" or a refresh. */
	retry: () => Promise<void> = () => this.reload();
	#cursor: string | null = null;
	#ctrl: AbortController | null = null;
	#head: AbortController | null = null;
	#pending: Promise<void> | null = null;

	constructor(
		private path: () => string,
		private limit = 50,
		/**
		 * Rows change or leave the list, as open incidents do: a refresh reads every loaded page again. Without it
		 * a refresh reads page one, for a history whose old rows stay as they are.
		 */
		private whole = false
	) {}

	#page = (cursor: string | null, signal: AbortSignal) =>
		api.get<Page<T>>(this.path(), { query: { limit: this.limit, cursor }, signal });

	#show(items: T[], cursor: string | null) {
		this.items = items;
		this.#cursor = cursor;
		this.more = cursor != null;
	}

	#fail(e: unknown, retry: () => Promise<void>) {
		this.error = e instanceof ApiError ? e : new ApiError(0, 'network', String(e));
		this.retry = retry;
	}

	async #read(cursor: string | null, changed: boolean) {
		// A refresh still in flight read the list as it was before.
		this.#head?.abort();
		this.#ctrl?.abort();
		const ctrl = (this.#ctrl = new AbortController());
		this.loading = true;
		if (changed) {
			this.stale = true;
			this.error = null;
		}
		try {
			const p = await this.#page(cursor, ctrl.signal);
			this.#show(cursor ? [...this.items, ...p.items] : p.items, p.next_cursor);
			this.error = null;
		} catch (e) {
			if (ctrl.signal.aborted) return;
			if (changed) this.#show([], null);
			this.#fail(e, () => this.#start(cursor, changed));
		} finally {
			if (!ctrl.signal.aborted) this.loading = this.stale = false;
		}
	}

	#start(cursor: string | null, changed = false) {
		const load = this.#read(cursor, changed).finally(() => {
			if (this.#pending === load) this.#pending = null;
		});
		return (this.#pending = load);
	}

	/**
	 * Reads page one again and puts it on top, keeping the older pages already shown (a polled
	 * list), or reads all of them (`whole`); `key` identifies an item. A page that does not reach the
	 * older ones starts the list over.
	 */
	refresh = async (key: Key<T>): Promise<void> => {
		this.#head?.abort();
		const ctrl = (this.#head = new AbortController());
		// "Show more" first: a refresh that moved the end of the list would make its page the wrong one.
		await this.#pending;
		if (ctrl.signal.aborted) return;
		try {
			const p = await this.#page(null, ctrl.signal);
			let { items, next_cursor: cursor } = p;
			if (this.whole) {
				while (cursor && items.length < this.items.length) {
					const next = await this.#page(cursor, ctrl.signal);
					items = [...items, ...next.items];
					cursor = next.next_cursor;
				}
				this.#show(items, cursor);
			} else {
				const m = mergeHead(this.items, items, key);
				// The last page holds the whole list: what followed it is gone from the list.
				if (cursor && m.joined) this.items = m.items;
				else this.#show(items, cursor);
			}
			this.error = null;
		} catch (e) {
			if (ctrl.signal.aborted) return;
			this.#fail(e, () => this.refresh(key));
		} finally {
			if (!ctrl.signal.aborted) this.loading = false;
		}
	};

	/** Reads page one anew. */
	reload = () => this.#start(null);
	/** Reads page one of other rows, after a filter of the path changed: the old ones go, on a failure too. */
	restart = () => this.#start(null, true);
	loadMore = () => this.#start(this.#cursor);
	stop = () => {
		this.#ctrl?.abort();
		this.#head?.abort();
	};

	/**
	 * Reads the list anew and refreshes it every `every` ms; returns the stop function, for an `$effect` that reads
	 * the filters of the path.
	 */
	watch(key: Key<T>, every: number) {
		let started = false;
		// The poll only times the reads and moves the connection dot; the list holds the data.
		const ticker = poll(async () => {
			const read = started ? this.refresh(key) : this.restart();
			started = true;
			await read;
			if (this.error) throw this.error;
		}, every);
		const stop = ticker.start();
		return () => {
			stop();
			this.stop();
		};
	}
}

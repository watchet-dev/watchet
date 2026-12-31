// Live data is polled (no SSE in v0.1, O-15). A resource loads once, then reloads every `every` ms
// while the tab is visible, and reports the last poll result to the connection store. A reload merges
// into the previous data (reconcile.ts), so only the values that changed update on the page.
import { connection } from '#lib/stores/connection.svelte.js';
import { ApiError } from './http.js';
import { reconcile } from './reconcile.js';

export class Resource<T> {
	data = $state<T | undefined>(undefined);
	error = $state<ApiError | null>(null);
	loading = $state(true);

	#timer: ReturnType<typeof setTimeout> | undefined;
	#stopped = false;
	#ctrl: AbortController | null = null;

	constructor(
		private load: (signal: AbortSignal) => Promise<T>,
		/** Milliseconds between polls, or a function read before each schedule. */
		private every: number | (() => number) = 0
	) {}

	/** Starts loading; returns the stop function, so `$effect(() => res.start())` cleans up itself. */
	start = () => {
		this.#stopped = false;
		void this.refresh();
		const vis = () => {
			if (document.visibilityState === 'visible') void this.refresh();
		};
		document.addEventListener('visibilitychange', vis);
		return () => {
			this.#stopped = true;
			clearTimeout(this.#timer);
			this.#ctrl?.abort();
			document.removeEventListener('visibilitychange', vis);
		};
	};

	refresh = async () => {
		clearTimeout(this.#timer);
		this.#ctrl?.abort();
		const ctrl = (this.#ctrl = new AbortController());
		try {
			const fresh = await this.load(ctrl.signal);
			// A later refresh took over, for a loader that does not pass the signal on.
			if (ctrl.signal.aborted) return;
			this.data = reconcile(this.data, fresh);
			this.error = null;
			connection.ok();
		} catch (e) {
			if (ctrl.signal.aborted) return;
			this.error = e instanceof ApiError ? e : new ApiError(0, 'network', String(e));
			if (this.error.isNetwork || this.error.status >= 500) connection.failed();
		} finally {
			if (!ctrl.signal.aborted) this.loading = false;
		}
		const every = typeof this.every === 'function' ? this.every() : this.every;
		if (every > 0 && !this.#stopped && document.visibilityState === 'visible')
			this.#timer = setTimeout(() => void this.refresh(), every);
	};
}

/**
 * Usage in a component:
 *   const sites = poll((signal) => api.get<Page<Site>>(ws(slug, '/sites'), { signal }), 15_000);
 *   $effect(() => sites.start());
 */
export const poll = <T>(
	load: (signal: AbortSignal) => Promise<T>,
	every: number | (() => number) = 0
) => new Resource(load, every);

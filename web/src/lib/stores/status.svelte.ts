// Status store (stage-0 spec, "Nav registry"): the nav badges of the open workspace, from the
// dashboard summary polled every 60 s. Every sidebar instance (desktop and the mobile drawer)
// watches the same workspace, so they share one poll.
import { untrack } from 'svelte';
import { api, ws } from '#lib/api/http.js';
import { poll, type Resource } from '#lib/api/poll.svelte.js';
import type { Summary } from '#lib/api/types/overview.js';
import { navBadges, type NavBadge } from '#lib/components/layout/badges.js';

const EVERY = 60_000;

class Status {
	#watched = $state<{ slug: string; res: Resource<Summary>; stop: () => void } | null>(null);
	#users = 0;

	/** Badge per nav item id; empty until the first summary and for items without a problem. */
	badges = $derived<Record<string, NavBadge>>(
		this.#watched?.res.data ? navBadges(this.#watched.res.data) : {}
	);

	/**
	 * Starts polling `slug` (or joins the running poll); returns the function that leaves it. Reads
	 * nothing reactively, so a caller's `$effect` depends only on its own `slug`.
	 */
	watch(slug: string) {
		untrack(() => {
			if (this.#watched?.slug === slug) return;
			this.#watched?.stop();
			const res = poll(
				(signal) => api.get<Summary>(ws(slug, '/dashboard/summary'), { signal }),
				EVERY
			);
			this.#watched = { slug, res, stop: res.start() };
		});
		this.#users++;
		return () => {
			if (--this.#users > 0) return;
			this.#watched?.stop();
			this.#watched = null;
		};
	}
}

export const status = new Status();

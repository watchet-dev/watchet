// 24 h sparklines of the issue table. The API has one histogram per issue (route 130), so the table
// loads them one at a time and reloads one only when that issue's event count changed since.
import { api } from '#lib/api/http.js';
import type { Histogram, Issue } from '#lib/api/types/errors.js';

export class Sparks {
	hist = $state<Record<string, Histogram>>({});
	/** Event count each sparkline was loaded at; plain bookkeeping, not rendered. */
	#seen: Record<string, number> = {};
	#queue: Issue[] = [];
	#running = false;

	constructor(private base: () => string) {}

	/** Queues the issues whose sparkline is missing or out of date. */
	want(issues: Issue[]) {
		for (const i of issues) {
			if (this.#seen[i.id] === i.event_count) continue;
			this.#seen[i.id] = i.event_count;
			this.#queue.push(i);
		}
		void this.#drain();
	}

	stop() {
		this.#queue = [];
	}

	async #drain() {
		if (this.#running) return;
		this.#running = true;
		for (let i = this.#queue.shift(); i; i = this.#queue.shift()) {
			try {
				const h = await api.get<Histogram>(`${this.base()}/issues/${i.id}/histogram`, {
					query: { hours: 24 }
				});
				this.hist[i.id] = h;
			} catch {
				// A missing sparkline is not worth an error on the row; it is retried on the next change.
				delete this.#seen[i.id];
			}
		}
		this.#running = false;
	}
}

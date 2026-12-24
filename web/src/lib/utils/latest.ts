/**
 * Sends values one at a time, for settings saved on every change: of those that come while a request is under way only
 * the last is sent. `settled` runs when nothing is left (null) or a send failed (its error); a failure drops what waits.
 */
export function latest<T>(
	send: (value: T) => Promise<unknown>,
	settled: (error: unknown) => void
): (value: T) => void {
	let waiting: { value: T } | null = null;
	let running = false;

	async function run() {
		running = true;
		let error: unknown = null;
		try {
			while (waiting) {
				const { value } = waiting;
				waiting = null;
				await send(value);
			}
		} catch (e) {
			error = e;
		}
		waiting = null;
		running = false;
		settled(error);
	}

	return (value) => {
		waiting = { value };
		if (!running) void run();
	};
}

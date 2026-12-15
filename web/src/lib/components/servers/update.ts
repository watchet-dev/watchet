import type { Command } from '#lib/api/types/servers.js';

// A stable release tag: 1.2.3 or v1.2.3.
const STABLE = /^v?(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$/;
// A build after a tag, as git describe names it (1.2.3-5-gabc123); it sorts after that tag.
const AFTER_TAG =
	/^v?(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})(?:-[1-9]\d*-g[0-9a-f]{4,40})?$/;

const parts = (version: string, pattern: RegExp) => pattern.exec(version)?.slice(1).map(Number);

const isActive = (state?: Command['state']) =>
	state === 'pending' || state === 'sent' || state === 'acked';

/** Commands poll often only while an update runs. */
export const pollEvery = (state?: Command['state']) => (isActive(state) ? 3_000 : 30_000);

export function updateState(
	current: string,
	release: string,
	permitted: boolean,
	state?: Command['state'],
	result?: unknown
) {
	const from = parts(current, AFTER_TAG),
		to = parts(release, STABLE);
	// The server's version refreshes later than the command list; a done update to this release counts.
	const reached =
		state === 'done' &&
		typeof result === 'object' &&
		result !== null &&
		'version' in result &&
		result.version === release;
	const available =
		!reached &&
		Boolean(from && to && (to.map((n, i) => n - from[i]).find((n) => n !== 0) ?? 0) > 0);
	const active = isActive(state);
	const step = result && typeof result === 'object' && 'phase' in result ? result.phase : null;
	const phase = active
		? step === 'downloading' || step === 'verifying' || step === 'restarting'
			? step
			: 'pending'
		: state;
	return { available, action: available && permitted && !active, phase };
}

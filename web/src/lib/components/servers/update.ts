import type { Command } from '#lib/api/types/servers.js';

function parts(version: string) {
	return /^v?(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$/
		.exec(version)
		?.slice(1)
		.map(Number);
}

export function updateState(
	current: string,
	release: string,
	permitted: boolean,
	state?: Command['state'],
	result?: unknown
) {
	const from = parts(current),
		to = parts(release);
	const available = Boolean(
		from && to && (to.map((n, i) => n - from[i]).find((n) => n !== 0) ?? 0) > 0
	);
	const active = state === 'pending' || state === 'sent' || state === 'acked';
	const step = result && typeof result === 'object' && 'phase' in result ? result.phase : null;
	const phase = active
		? step === 'downloading' || step === 'verifying' || step === 'restarting'
			? step
			: 'pending'
		: state;
	return { available, action: available && permitted && !active, phase };
}

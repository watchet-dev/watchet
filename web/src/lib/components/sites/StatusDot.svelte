<script lang="ts">
	// DESIGN.md "Status dot": 8px with a 3px halo; danger and warning dots pulse.
	import type { Tone } from './format.js';
	import { toneColor } from './ui.js';

	type Props = { tone: Tone; label?: string };
	let { tone, label }: Props = $props();
	const pulse = $derived(tone === 'bad' || tone === 'warn');
</script>

<span
	class="inline-block size-2 shrink-0 rounded-full"
	class:dot-pulse={pulse}
	style:background={toneColor[tone]}
	style:--c={toneColor[tone]}
	style:box-shadow="0 0 0 3px color-mix(in srgb, {toneColor[tone]} 20%, transparent)"
	role={label ? 'img' : undefined}
	aria-label={label}
></span>

<style>
	.dot-pulse {
		animation: dot-pulse 1.6s infinite;
	}
	@keyframes dot-pulse {
		0% {
			box-shadow: 0 0 0 3px color-mix(in srgb, var(--c) 30%, transparent);
		}
		100% {
			box-shadow: 0 0 0 6px transparent;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.dot-pulse {
			animation: none;
		}
	}
</style>

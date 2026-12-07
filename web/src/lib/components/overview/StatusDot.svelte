<script lang="ts">
	// DESIGN.md "Status dot": 8px dot with a 3px halo; danger and warning dots pulse while ongoing.
	import { cn } from '#lib/utils.js';
	import { toneBg, toneHex, type Tone } from './tone.js';

	type Props = { tone: Tone; pulse?: boolean; class?: string };
	let { tone, pulse = false, class: klass }: Props = $props();
</script>

<span
	class={cn(
		'dot inline-block size-2 shrink-0 rounded-full',
		toneBg[tone],
		pulse && (tone === 'danger' || tone === 'warning') && 'pulse',
		klass
	)}
	style:--dot={toneHex[tone]}
	aria-hidden="true"
></span>

<style>
	.dot {
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--dot) 20%, transparent);
	}
	.pulse {
		animation: pulse 1.6s ease-out infinite;
	}
	@keyframes pulse {
		0% {
			box-shadow: 0 0 0 0 color-mix(in srgb, var(--dot) 40%, transparent);
		}
		100% {
			box-shadow: 0 0 0 6px color-mix(in srgb, var(--dot) 0%, transparent);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.pulse {
			animation: none;
		}
	}
</style>

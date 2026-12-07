<script lang="ts">
	// DESIGN.md "Status dot": 8 px with a 3 px halo; only danger and warning dots may pulse.
	import { cn } from '#lib/utils.js';
	import { tones, type Tone } from './styles.js';

	type Props = { tone: Tone; pulse?: boolean; label?: string; class?: string };
	let { tone, pulse = false, label, class: cls }: Props = $props();
	const live = $derived(pulse && (tone === 'danger' || tone === 'warning'));
</script>

<span
	class={cn(
		'dot inline-block size-2 shrink-0 rounded-full',
		tones[tone].fill,
		tones[tone].text,
		cls
	)}
	class:pulse={live}
	role={label ? 'img' : undefined}
	aria-label={label}
	aria-hidden={label ? undefined : 'true'}
></span>

<style>
	.dot {
		box-shadow: 0 0 0 3px color-mix(in srgb, currentColor 20%, transparent);
	}
	.pulse {
		animation: halo 1.6s infinite;
	}
	@keyframes halo {
		0% {
			box-shadow: 0 0 0 0 color-mix(in srgb, currentColor 40%, transparent);
		}
		100% {
			box-shadow: 0 0 0 6px transparent;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.pulse {
			animation: none;
		}
	}
</style>

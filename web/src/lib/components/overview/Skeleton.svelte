<script lang="ts">
	// DESIGN.md "Loading": fill-hover blocks with a shimmer, shown after 300 ms.
	import { cn } from '#lib/utils.js';

	type Props = { class?: string };
	let { class: klass }: Props = $props();

	let shown = $state(false);
	$effect(() => {
		const id = setTimeout(() => (shown = true), 300);
		return () => clearTimeout(id);
	});
</script>

<div class={cn('skeleton rounded-sm bg-fill-hover', !shown && 'invisible', klass)}></div>

<style>
	.skeleton {
		animation: shimmer 1.5s ease-in-out infinite;
	}
	@keyframes shimmer {
		50% {
			opacity: 0.5;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.skeleton {
			animation: none;
		}
	}
</style>

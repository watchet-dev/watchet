<script lang="ts">
	// DESIGN.md "Loading": fill-hover blocks with a shimmer, shown after 300 ms.
	import { cn } from '#lib/utils.js';

	type Props = { class?: string };
	let { class: cls = '' }: Props = $props();
	let shown = $state(false);
	$effect(() => {
		const id = setTimeout(() => (shown = true), 300);
		return () => clearTimeout(id);
	});
</script>

<div
	class={cn('rounded-sm bg-fill-hover', shown ? 'sk opacity-100' : 'opacity-0', cls)}
	aria-hidden="true"
></div>

<style>
	.sk {
		animation: sk 1.5s ease-in-out infinite;
	}
	@keyframes sk {
		50% {
			opacity: 0.5;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.sk {
			animation: none;
		}
	}
</style>

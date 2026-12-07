<script lang="ts">
	// Loading placeholder rows, shown only after 150 ms so fast answers do not flash
	// (stage-0 spec, "Common rules").
	type Props = { rows?: number; height?: number; label?: string };
	let { rows = 3, height = 40, label }: Props = $props();

	let shown = $state(false);
	$effect(() => {
		const id = setTimeout(() => (shown = true), 150);
		return () => clearTimeout(id);
	});
</script>

<div role="status" aria-busy="true" aria-label={label} class="grid gap-2">
	{#if shown}
		{#each { length: rows }, i (i)}
			<div
				class="skel rounded-lg bg-surface-raised"
				style:height="{height}px"
				style:opacity={1 - i * (0.6 / rows)}
			></div>
		{/each}
	{/if}
</div>

<style>
	.skel {
		animation: fade 1.4s ease-in-out infinite;
	}
	@keyframes fade {
		50% {
			filter: brightness(1.35);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.skel {
			animation: none;
		}
	}
</style>

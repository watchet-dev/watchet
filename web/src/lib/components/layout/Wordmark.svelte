<script lang="ts">
	import type { ClassValue } from 'svelte/elements';

	// compact shows only the gradient W (collapsed sidebar); the full name stays readable to screen readers.
	let { compact = false, class: className }: { compact?: boolean; class?: ClassValue } = $props();
</script>

<span class={['font-bold tracking-[-0.02em]', className]}>
	<span class="wordmark-w" aria-hidden={compact}>W</span>{#if compact}<span class="sr-only">
			Watchet
		</span>{:else}atchet{/if}
</span>

<style>
	/* The gradient of docs/brand/watchet-logo.svg, stretched over the letter. */
	.wordmark-w {
		background-image: linear-gradient(
			to right,
			#29ea9e 0%,
			#29ea9e 16.76%,
			#0091ff 30.29%,
			#0091ff 34.71%,
			#ff5a5f 44.41%,
			#ff5a5f 53.24%,
			#f08a3c 63.53%,
			#f08a3c 69.12%,
			#29ea9e 82.94%,
			#29ea9e 100%
		);
		background-clip: text;
		color: transparent;
	}
</style>

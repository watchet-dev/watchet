<script lang="ts">
	// DESIGN.md "Stat tile": label, metric, an optional sub line.
	import type { Snippet } from 'svelte';
	import { card } from './ui.js';

	type Props = { label: string; value: Snippet; sub?: Snippet };
	let { label, value, sub }: Props = $props();
</script>

<div class="{card} px-5 py-4">
	<div class="text-xs text-text-muted">{label}</div>
	<div class="mt-1 text-2xl leading-8 font-semibold tracking-tight tabular-nums">
		{@render value()}
	</div>
	{#if sub}<div class="text-xs text-text-muted">{@render sub()}</div>{/if}
</div>

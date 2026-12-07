<script lang="ts">
	import type { Snippet } from 'svelte';
	import { card } from './ui.js';

	type Props = { label: string; value: Snippet; note?: Snippet };
	let { label, value, note }: Props = $props();
</script>

<div class="{card} px-5 py-4">
	<div class="text-[13px] text-text-secondary">{label}</div>
	<div
		class="mt-1.5 text-[26px] leading-9 font-semibold tracking-tight text-text-primary tabular-nums"
	>
		{@render value()}
	</div>
	{#if note}<div class="mt-1 truncate text-[13px] text-text-tertiary">{@render note()}</div>{/if}
</div>

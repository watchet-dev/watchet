<script lang="ts">
	import type { Snippet } from 'svelte';
	import { card } from './ui.js';
	type Props = { title: string; value?: string; unit?: string; children: Snippet };
	let { title, value = '', unit = '', children }: Props = $props();
</script>

<section class="{card} min-w-0 px-5 pt-4 pb-4">
	<header class="mb-3 flex items-baseline justify-between gap-3">
		<h3 class="text-[15px] font-semibold">{title}</h3>
		{#if value}
			<span class="text-xl font-semibold tabular-nums">
				{value}{#if unit}<span class="ml-0.5 text-xs text-text-tertiary">{unit}</span>{/if}
			</span>
		{/if}
	</header>
	{@render children()}
</section>

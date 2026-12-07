<script lang="ts">
	// A chart card: title, the current value on the right, then the chart.
	import type { Snippet } from 'svelte';
	import * as Card from '#lib/components/ui/card/index.js';

	type Props = { title: string; value?: string; unit?: string; children: Snippet };
	let { title, value = '', unit = '', children }: Props = $props();
</script>

<Card.Root class="min-w-0">
	<Card.Header class="flex items-baseline justify-between gap-3">
		<Card.Title>{title}</Card.Title>
		{#if value}
			<span class="text-xl font-semibold tabular-nums">
				{value}{#if unit}<span class="ml-0.5 text-xs text-text-tertiary">{unit}</span>{/if}
			</span>
		{/if}
	</Card.Header>
	<Card.Content>{@render children()}</Card.Content>
</Card.Root>

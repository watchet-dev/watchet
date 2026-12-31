<script lang="ts">
	// A chart card: title, the current value on the right, then the chart.
	import type { Snippet } from 'svelte';
	import InfoTip from '#lib/components/common/InfoTip.svelte';
	import * as Card from '#lib/components/ui/card/index.js';

	type Props = { title: string; info?: string; value?: string; unit?: string; children: Snippet };
	let { title, info, value = '', unit = '', children }: Props = $props();
</script>

<Card.Root class="min-w-0">
	<Card.Header class="flex items-baseline justify-between gap-3">
		<Card.Title class="flex items-center gap-1.5">
			{title}{#if info}<InfoTip text={info} />{/if}
		</Card.Title>
		{#if value}
			<span class="text-xl font-semibold whitespace-nowrap tabular-nums">
				{value}{#if unit}<span class="ml-0.5 text-xs text-text-tertiary">{unit}</span>{/if}
			</span>
		{/if}
	</Card.Header>
	<Card.Content>{@render children()}</Card.Content>
</Card.Root>

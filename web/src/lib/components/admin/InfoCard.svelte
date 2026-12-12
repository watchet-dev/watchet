<script lang="ts">
	// A card of label/value rows (system facts).
	import type { Snippet } from 'svelte';
	import * as Card from '#lib/components/ui/card/index.js';

	type Props = {
		title: string;
		rows: { label: string; value: string; mono?: boolean }[];
		badge?: Snippet;
	};
	let { title, rows, badge }: Props = $props();
</script>

<Card.Root>
	<Card.Header class="pb-2">
		<Card.Title>{title}</Card.Title>
		{#if badge}<Card.Action>{@render badge()}</Card.Action>{/if}
	</Card.Header>
	<dl class="px-5 pb-3">
		{#each rows as r (r.label)}
			<div class="flex items-baseline gap-4 border-b border-border-subtle py-2 last:border-b-0">
				<dt class="w-36 shrink-0 text-[0.8125rem] text-text-tertiary">{r.label}</dt>
				<dd
					class="min-w-0 flex-1 truncate text-[0.8125rem] tabular-nums {r.mono
						? 'font-mono text-xs'
						: ''}"
					title={r.value}
				>
					{r.value}
				</dd>
			</div>
		{/each}
	</dl>
</Card.Root>

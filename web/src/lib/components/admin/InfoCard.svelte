<script lang="ts">
	// A card of label/value rows (system facts).
	import type { Snippet } from 'svelte';

	type Props = {
		title: string;
		rows: { label: string; value: string; mono?: boolean }[];
		badge?: Snippet;
	};
	let { title, rows, badge }: Props = $props();
</script>

<section class="rounded-xl border border-border-subtle bg-surface">
	<header class="flex items-center gap-2 px-5 pt-4 pb-2">
		<h2 class="text-[15px] font-semibold">{title}</h2>
		{#if badge}<div class="ml-auto">{@render badge()}</div>{/if}
	</header>
	<dl class="px-5 pb-3">
		{#each rows as r (r.label)}
			<div class="flex items-baseline gap-4 border-b border-border-subtle py-2 last:border-b-0">
				<dt class="w-36 shrink-0 text-[13px] text-text-tertiary">{r.label}</dt>
				<dd
					class="min-w-0 flex-1 truncate text-[13px] tabular-nums {r.mono
						? 'font-mono text-xs'
						: ''}"
					title={r.value}
				>
					{r.value}
				</dd>
			</div>
		{/each}
	</dl>
</section>

<script lang="ts">
	// A card with a title row (DESIGN.md "Card").
	import type { Snippet } from 'svelte';
	import { card } from '#lib/components/common/styles.js';

	type Props = { title: string; text?: string; actions?: Snippet; children: Snippet };
	let { title, text, actions, children }: Props = $props();
	const id = $props.id();
</script>

<section class="{card} p-5" aria-labelledby={id}>
	<div class="mb-4 flex items-start gap-4 max-sm:flex-col">
		<div>
			<h2 {id} class="text-base font-semibold">{title}</h2>
			{#if text}<p class="mt-0.5 text-[0.8125rem] text-text-secondary">{text}</p>{/if}
		</div>
		{#if actions}<div class="flex gap-2 sm:ml-auto">{@render actions()}</div>{/if}
	</div>
	{@render children()}
</section>

<script lang="ts">
	// Page title row (mockup L `ph()`): the page's only h1, an optional subtitle, actions on the right.
	import type { Snippet } from 'svelte';

	type Props = { title: string; subtitle?: string; back?: Snippet; actions?: Snippet };
	let { title, subtitle, back, actions }: Props = $props();
</script>

<svelte:head>
	<title>{title} · Watchet</title>
</svelte:head>

<div class="mb-6 flex flex-wrap items-end gap-4">
	<div class="min-w-0">
		{#if back}<div class="mb-2">{@render back()}</div>{/if}
		<h1 class="text-2xl leading-8 font-semibold tracking-[-0.02em]">{title}</h1>
		{#if subtitle}<p class="mt-0.5 text-[0.8125rem] text-text-muted">{subtitle}</p>{/if}
	</div>
	{#if actions}<div class="ml-auto flex flex-wrap items-center justify-end gap-2">
			{@render actions()}
		</div>{/if}
</div>

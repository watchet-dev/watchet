<script lang="ts">
	// Page title row (mockup L `ph()`): the page's only h1, an optional subtitle, actions on the right.
	// A page under another one passes `backHref`: a back arrow before the title leads there.
	import type { Snippet } from 'svelte';
	import BackLink from './BackLink.svelte';

	type Props = { title: string; subtitle?: string; backHref?: string; actions?: Snippet };
	let { title, subtitle, backHref, actions }: Props = $props();
</script>

<svelte:head>
	<title>{title} · Watchet</title>
</svelte:head>

<div class="mb-6 flex flex-wrap items-end gap-4">
	<div class="min-w-0">
		<div class="flex items-center gap-2">
			{#if backHref}<BackLink href={backHref} />{/if}
			<h1 class="text-2xl leading-8 font-semibold tracking-[-0.02em]">{title}</h1>
		</div>
		{#if subtitle}<p class="mt-0.5 text-[0.8125rem] text-text-muted">{subtitle}</p>{/if}
	</div>
	{#if actions}<div class="ml-auto flex flex-wrap items-center justify-end gap-2">
			{@render actions()}
		</div>{/if}
</div>

<script lang="ts">
	import type { Snippet } from 'svelte';

	type Props = { title: string; subtitle?: string; back?: Snippet; children?: Snippet };
	let { title, subtitle, back, children }: Props = $props();
</script>

<header class="mb-6 flex items-end gap-4">
	<div class="min-w-0 flex-1">
		{#if back}<div class="mb-2">{@render back()}</div>{/if}
		<h1 class="truncate text-2xl font-semibold tracking-tight text-text-primary">{title}</h1>
		{#if subtitle}<p class="mt-1 text-sm text-text-secondary">{subtitle}</p>{/if}
	</div>
	{#if children}<div class="flex shrink-0 items-center gap-2">{@render children()}</div>{/if}
</header>

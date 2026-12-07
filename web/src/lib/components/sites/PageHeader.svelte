<script lang="ts">
	// docs/design/app.md "Page header": title, description below, actions on the title line.
	import type { Snippet } from 'svelte';

	type Props = {
		title: string;
		description?: string;
		badge?: Snippet;
		meta?: Snippet;
		actions?: Snippet;
	};
	let { title, description, badge, meta, actions }: Props = $props();
</script>

<header class="mb-6 flex items-start gap-4">
	<div class="min-w-0 flex-1">
		<div class="flex items-center gap-3">
			<h1 class="truncate text-2xl leading-8 font-semibold tracking-tight">{title}</h1>
			{@render badge?.()}
		</div>
		{#if description}<p class="mt-1 text-sm text-text-secondary">{description}</p>{/if}
		{#if meta}<div class="mt-1 flex flex-wrap items-center gap-x-3 text-xs text-text-tertiary">
				{@render meta()}
			</div>{/if}
	</div>
	{#if actions}<div class="flex shrink-0 items-center gap-2">{@render actions()}</div>{/if}
</header>

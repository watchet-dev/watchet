<script lang="ts">
	// Page header: one h1, a description line, actions on the right (primary last).
	import type { Snippet } from 'svelte';

	type Props = { title: string; description?: string; actions?: Snippet };
	let { title, description, actions }: Props = $props();
</script>

<header class="mb-6 flex items-end gap-4">
	<div class="min-w-0">
		<h1 class="text-2xl leading-8 font-semibold tracking-[-0.02em]">{title}</h1>
		{#if description}<p class="mt-0.5 text-[13px] text-text-muted">{description}</p>{/if}
	</div>
	{#if actions}<div class="ml-auto flex items-center gap-2">{@render actions()}</div>{/if}
</header>

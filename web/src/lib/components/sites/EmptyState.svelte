<script lang="ts">
	// DESIGN.md "Empty": a 40px icon box, title, description, then the primary action.
	import type { Component, Snippet } from 'svelte';

	type Props = { icon: Component; title: string; text?: string; action?: Snippet };
	let { icon: Icon, title, text, action }: Props = $props();
</script>

<div class="flex flex-col items-center px-6 py-14 text-center">
	<div
		class="grid size-10 place-items-center rounded-lg border border-border-default bg-surface-raised text-text-tertiary"
	>
		<Icon class="size-5" />
	</div>
	<div class="mt-3 text-[15px] font-semibold">{title}</div>
	{#if text}<p class="mt-1 max-w-[400px] text-sm text-text-secondary">{text}</p>{/if}
	{#if action}<div class="mt-4">{@render action()}</div>{/if}
</div>

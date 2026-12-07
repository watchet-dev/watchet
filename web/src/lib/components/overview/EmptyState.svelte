<script lang="ts">
	// DESIGN.md "Empty": icon tile, title, description, then the primary action.
	import type { Component, Snippet } from 'svelte';

	type Props = { icon: Component; title: string; text?: string; children?: Snippet };
	let { icon: Icon, title, text, children }: Props = $props();
</script>

<div class="flex flex-col items-center px-6 py-12 text-center">
	<div
		class="mb-4 flex size-10 items-center justify-center rounded-lg border border-border-subtle bg-surface-raised"
	>
		<Icon class="size-5 text-text-secondary" />
	</div>
	<h3 class="text-base leading-6 font-semibold tracking-[-0.01em]">{title}</h3>
	{#if text}
		<p class="mt-1 max-w-[400px] text-[13px] leading-5 text-text-secondary">{text}</p>
	{/if}
	{#if children}<div class="mt-4">{@render children()}</div>{/if}
</div>

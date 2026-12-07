<script lang="ts">
	// Empty state: icon square, title, one line of explanation, optional action.
	import type { Component, Snippet } from 'svelte';

	type Props = { icon: Component; title: string; text?: string; action?: Snippet };
	let { icon: Icon, title, text, action }: Props = $props();
</script>

<div class="flex flex-col items-center gap-2 px-6 py-12 text-center">
	<div
		class="mb-1 flex size-10 items-center justify-center rounded-lg border border-border-subtle bg-surface-raised"
	>
		<Icon class="size-5 text-text-tertiary" />
	</div>
	<h3 class="text-base font-semibold tracking-[-0.01em]">{title}</h3>
	{#if text}<p class="max-w-[400px] text-[13px] text-text-secondary">{text}</p>{/if}
	{#if action}<div class="mt-2">{@render action()}</div>{/if}
</div>

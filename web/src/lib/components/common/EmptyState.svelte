<script lang="ts">
	// docs/design/app.md "Empty": a 40 px icon box, title, one line of explanation, then the action.
	import type { Component, Snippet } from 'svelte';

	type Props = { title: string; text?: string; icon?: Component; actions?: Snippet };
	let { title, text, icon: Icon, actions }: Props = $props();
</script>

<div class="flex flex-col items-center px-6 py-12 text-center">
	{#if Icon}
		<div
			class="mb-4 grid size-10 place-items-center rounded-lg border border-border-subtle bg-surface-raised text-text-tertiary"
		>
			<Icon class="size-5" aria-hidden="true" />
		</div>
	{/if}
	<p class="text-[0.9375rem] leading-6 font-semibold tracking-[-0.01em]">{title}</p>
	{#if text}<p class="mt-1 max-w-[25rem] text-[0.8125rem] leading-5 text-text-secondary">
			{text}
		</p>{/if}
	{#if actions}<div class="mt-4 flex gap-2">{@render actions()}</div>{/if}
</div>

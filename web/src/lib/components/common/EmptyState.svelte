<script lang="ts">
	// An empty list or page: icon, title, one line of explanation, an optional action.
	import type { Component, Snippet } from 'svelte';

	type Props = { title: string; text?: string; icon?: Component; actions?: Snippet };
	let { title, text, icon: Icon, actions }: Props = $props();
</script>

<div class="grid justify-items-center gap-2 px-6 py-12 text-center">
	{#if Icon}
		<div
			class="mb-1 grid size-10 place-items-center rounded-lg border border-border-subtle bg-surface-raised text-text-tertiary"
		>
			<Icon size={18} aria-hidden="true" />
		</div>
	{/if}
	<p class="font-semibold">{title}</p>
	{#if text}<p class="max-w-md text-[13px] text-text-tertiary">{text}</p>{/if}
	{#if actions}<div class="mt-2 flex gap-2">{@render actions()}</div>{/if}
</div>

<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	type Props = { icon: Component; title: string; text?: string; action?: Snippet };
	let { icon: Icon, title, text = '', action }: Props = $props();
</script>

<div class="flex flex-col items-center px-6 py-14 text-center">
	<div
		class="flex size-10 items-center justify-center rounded-lg border border-border-subtle bg-surface-raised"
	>
		<Icon class="size-5 text-text-secondary" />
	</div>
	<div class="mt-4 text-[15px] font-semibold">{title}</div>
	{#if text}<p class="mt-1 max-w-[400px] text-[13px] text-text-secondary">{text}</p>{/if}
	{#if action}<div class="mt-5">{@render action()}</div>{/if}
</div>

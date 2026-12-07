<script lang="ts">
	// Segmented filter with counts (docs/design/app.md, "Segmented control").
	import { cn } from '#lib/utils.js';

	type Props = { items: { id: string; label: string; count?: number }[]; value: string };
	let { items, value = $bindable() }: Props = $props();
</script>

<div
	class="inline-flex h-8 items-center gap-0.5 rounded-md border border-border-default bg-canvas p-0.5"
>
	{#each items as it (it.id)}
		<button
			type="button"
			aria-pressed={value === it.id}
			class={cn(
				'flex h-full cursor-pointer items-center gap-1.5 rounded-sm px-2.5 text-[13px] font-medium',
				value === it.id
					? 'bg-surface-selected text-text-primary'
					: 'text-text-tertiary hover:text-text-primary'
			)}
			onclick={() => (value = it.id)}
		>
			{it.label}
			{#if it.count != null}<span class="font-mono text-xs text-text-muted">{it.count}</span>{/if}
		</button>
	{/each}
</div>

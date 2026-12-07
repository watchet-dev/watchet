<script lang="ts">
	// Segmented control (docs/design/app.md) on ui/toggle-group: one of a few values, optional
	// counts. A click on the active segment keeps it selected.
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';

	type Props = {
		items: { id: string; label: string; count?: number | null }[];
		value: string;
		label?: string;
		disabled?: boolean;
		class?: string;
	};
	let { items, value = $bindable(), label, disabled = false, class: cls }: Props = $props();
</script>

<ToggleGroup.Root
	type="single"
	bind:value={() => value, (v: string) => v && (value = v)}
	aria-label={label}
	{disabled}
	class={cls}
>
	{#each items as it (it.id)}
		<ToggleGroup.Item value={it.id}>
			{it.label}
			{#if it.count != null}<span class="font-mono text-xs text-text-muted">{it.count}</span>{/if}
		</ToggleGroup.Item>
	{/each}
</ToggleGroup.Root>

<script lang="ts">
	// A ui Checkbox with a label and a hint under it.
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Label } from '#lib/components/ui/label/index.js';

	type Props = { checked: boolean; label: string; hint?: string; disabled?: boolean };
	let { checked = $bindable(), label, hint, disabled = false }: Props = $props();
	const id = $props.id();
</script>

<div class="flex items-start gap-2.5">
	<Checkbox
		{id}
		class="mt-0.5"
		bind:checked
		{disabled}
		aria-describedby={hint ? `${id}-hint` : undefined}
	/>
	<span class="flex flex-col gap-1">
		<Label for={id} class={disabled ? 'cursor-not-allowed text-text-disabled' : undefined}>
			{label}
		</Label>
		{#if hint}<span id="{id}-hint" class="text-xs text-text-tertiary">{hint}</span>{/if}
	</span>
</div>

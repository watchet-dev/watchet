<script lang="ts">
	// Switch row (DESIGN.md "Switch"): label and help on the left, a 32x18 track on the right.
	import { Switch } from 'bits-ui';

	type Props = { checked: boolean; label: string; help?: string; disabled?: boolean };
	let { checked = $bindable(), label, help, disabled = false }: Props = $props();
	const id = $props.id();
</script>

<div class="flex items-start gap-4 py-2">
	<div class="min-w-0 flex-1">
		<label for={id} class="text-sm text-text-primary">{label}</label>
		{#if help}<p class="text-xs text-text-tertiary">{help}</p>{/if}
	</div>
	<Switch.Root
		{id}
		bind:checked
		{disabled}
		class="mt-0.5 inline-flex h-4.5 w-8 shrink-0 cursor-pointer items-center rounded-full bg-track p-0.5 transition-colors disabled:opacity-40 data-[state=checked]:bg-brand-blue"
	>
		<Switch.Thumb
			class="size-3.5 rounded-full bg-text-primary transition-transform data-[state=checked]:translate-x-3.5"
		/>
	</Switch.Root>
</div>

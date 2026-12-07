<script lang="ts">
	// DESIGN.md "Switch": 32x18 track, brand-blue when on, with a label and an optional hint.
	import { Switch } from 'bits-ui';

	type Props = { checked: boolean; label: string; hint?: string; disabled?: boolean };
	let { checked = $bindable(), label, hint, disabled = false }: Props = $props();
	const id = $props.id();
</script>

<div class="flex items-start gap-3" class:opacity-40={disabled}>
	<Switch.Root
		bind:checked
		{disabled}
		aria-labelledby={id}
		class="mt-0.5 inline-flex h-[18px] w-8 shrink-0 items-center rounded-full bg-track px-0.5 transition-colors data-[state=checked]:bg-brand-blue"
	>
		<Switch.Thumb
			class="block size-3.5 rounded-full bg-text-primary transition-transform data-[state=checked]:translate-x-3.5"
		/>
	</Switch.Root>
	<span class="flex flex-col">
		<span {id} class="text-[13px] text-text-primary">{label}</span>
		{#if hint}<span class="text-xs text-text-tertiary">{hint}</span>{/if}
	</span>
</div>

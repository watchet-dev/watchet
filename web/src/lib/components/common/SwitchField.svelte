<script lang="ts">
	// A ui Switch with its label and an optional hint (DESIGN.md "Switch"), centred on the text
	// block so a two-line hint does not leave the switch at the top edge.
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		checked: boolean;
		label: string;
		hint?: string;
		disabled?: boolean;
		class?: string;
	};
	let { checked = $bindable(), label, hint, disabled = false, class: cls }: Props = $props();
	const id = $props.id();
</script>

<div class={cn('flex items-center gap-3', cls)}>
	<Switch {id} bind:checked {disabled} aria-describedby={hint ? `${id}-hint` : undefined} />
	<span class="flex flex-col gap-0.5">
		<Label for={id} class={['font-normal', disabled && 'cursor-not-allowed text-text-disabled']}>
			{label}
		</Label>
		{#if hint}<span id="{id}-hint" class="text-xs text-text-tertiary">{hint}</span>{/if}
	</span>
</div>

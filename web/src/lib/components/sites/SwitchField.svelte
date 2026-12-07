<script lang="ts">
	// A ui Switch with its label and an optional hint (DESIGN.md "Switch"), until a shared form
	// field lands in common/.
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';

	type Props = { checked: boolean; label: string; hint?: string; disabled?: boolean };
	let { checked = $bindable(), label, hint, disabled = false }: Props = $props();
	const id = $props.id();
</script>

<div class="flex items-start gap-3">
	<Switch {id} bind:checked {disabled} aria-describedby={hint ? `${id}-hint` : undefined} />
	<span class="flex flex-col gap-0.5">
		<Label for={id} class="font-normal">{label}</Label>
		{#if hint}<span id="{id}-hint" class="text-xs text-text-tertiary">{hint}</span>{/if}
	</span>
</div>

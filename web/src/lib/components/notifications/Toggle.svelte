<script lang="ts">
	// DESIGN.md "Switch": 32x18 track, brand-blue when on.
	import { Switch } from 'bits-ui';

	type Props = {
		checked: boolean;
		label: string;
		disabled?: boolean;
		id?: string;
		onchange?: (v: boolean) => void;
	};
	let { checked = $bindable(), label, disabled = false, id, onchange }: Props = $props();
</script>

<Switch.Root
	{id}
	bind:checked
	{disabled}
	aria-label={label}
	onCheckedChange={onchange}
	class="inline-flex h-[18px] w-8 shrink-0 items-center rounded-full bg-track p-0.5 transition-colors disabled:cursor-not-allowed disabled:opacity-40 data-[state=checked]:bg-brand-blue"
>
	<Switch.Thumb
		class="block size-3.5 rounded-full bg-text-primary transition-transform data-[state=checked]:translate-x-3.5"
	/>
</Switch.Root>

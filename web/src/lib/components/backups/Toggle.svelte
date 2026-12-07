<script lang="ts">
	// DESIGN.md switch: 32x18 track, brand-blue when on.
	import { Switch } from 'bits-ui';

	type Props = {
		checked: boolean;
		disabled?: boolean;
		label: string;
		onChange: (v: boolean) => void;
	};
	let { checked, disabled = false, label, onChange }: Props = $props();
</script>

<Switch.Root
	{checked}
	{disabled}
	aria-label={label}
	title={label}
	onCheckedChange={onChange}
	class="inline-flex h-[18px] w-8 shrink-0 items-center rounded-full bg-track px-0.5 transition-colors disabled:opacity-40 data-[state=checked]:bg-brand-blue"
>
	<Switch.Thumb
		class="block size-3.5 rounded-full bg-text-primary transition-transform data-[state=checked]:translate-x-3.5"
	/>
</Switch.Root>

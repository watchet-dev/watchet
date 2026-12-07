<script lang="ts">
	import { Label as LabelPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		class: className,
		...restProps
	}: LabelPrimitive.RootProps = $props();
</script>

<LabelPrimitive.Root
	bind:ref
	data-slot="label"
	class={cn(
		'flex items-center gap-1.5 text-[13px] leading-[18px] font-medium text-text-secondary select-none peer-disabled:cursor-not-allowed peer-disabled:opacity-40',
		className
	)}
	{...restProps}
/>

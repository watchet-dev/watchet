<script lang="ts">
	import { Checkbox as CheckboxPrimitive } from 'bits-ui';
	import CheckIcon from '@lucide/svelte/icons/check';
	import MinusIcon from '@lucide/svelte/icons/minus';
	import { cn, type WithoutChildrenOrChild } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		checked = $bindable(false),
		indeterminate = $bindable(false),
		class: className,
		...restProps
	}: WithoutChildrenOrChild<CheckboxPrimitive.RootProps> = $props();
</script>

<CheckboxPrimitive.Root
	bind:ref
	data-slot="checkbox"
	class={cn(
		'peer relative flex size-4 shrink-0 cursor-pointer items-center justify-center rounded-sm border border-neutral-edge transition-colors duration-150 outline-none hover:border-border-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:border-border-default disabled:bg-fill-hover disabled:text-text-muted disabled:hover:border-border-default aria-invalid:border-danger aria-invalid:focus-visible:outline-danger data-[state=checked]:border-brand-blue data-[state=checked]:bg-brand-blue data-[state=checked]:text-on-accent disabled:data-[state=checked]:border-border-default disabled:data-[state=checked]:bg-fill-pressed disabled:data-[state=checked]:text-text-muted data-[state=indeterminate]:border-brand-blue data-[state=indeterminate]:bg-brand-blue data-[state=indeterminate]:text-on-accent disabled:data-[state=indeterminate]:border-border-default disabled:data-[state=indeterminate]:bg-fill-pressed disabled:data-[state=indeterminate]:text-text-muted',
		className
	)}
	bind:checked
	bind:indeterminate
	{...restProps}
>
	{#snippet children({ checked, indeterminate })}
		<div
			data-slot="checkbox-indicator"
			class="grid place-content-center text-current transition-none [&>svg]:size-3.5"
		>
			{#if checked}
				<CheckIcon />
			{:else if indeterminate}
				<MinusIcon />
			{/if}
		</div>
	{/snippet}
</CheckboxPrimitive.Root>

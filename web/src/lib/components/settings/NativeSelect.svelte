<script lang="ts">
	// A styled native <select>: short fixed option lists (roles, filters) need no listbox.
	import type { HTMLSelectAttributes } from 'svelte/elements';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import { cn } from '#lib/utils.js';

	type Props = Omit<HTMLSelectAttributes, 'value'> & {
		value?: string;
		options: { value: string; label: string }[];
		invalid?: boolean;
	};
	let { value = $bindable(), options, invalid = false, class: klass, ...rest }: Props = $props();
</script>

<div class={cn('relative', klass)}>
	<select
		bind:value
		aria-invalid={invalid || undefined}
		class={cn(
			'h-8 w-full cursor-pointer appearance-none rounded-md border border-border-strong bg-canvas pr-8 pl-2.5 text-sm text-text-primary hover:border-border-hover focus:border-focus-ring focus:ring-3 focus:ring-focus-halo focus:outline-none disabled:cursor-default disabled:opacity-40',
			invalid && 'border-danger focus:border-danger focus:ring-danger-halo'
		)}
		{...rest}
	>
		{#each options as o (o.value)}
			<option value={o.value}>{o.label}</option>
		{/each}
	</select>
	<ChevronDown
		class="pointer-events-none absolute top-1/2 right-2 size-4 -translate-y-1/2 text-text-tertiary"
	/>
</div>

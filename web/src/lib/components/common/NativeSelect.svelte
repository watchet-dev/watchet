<script lang="ts">
	// A native <select> in the input's look (DESIGN.md "Select", closed state): for short fixed
	// option lists (roles, filters) that need no listbox.
	import type { HTMLSelectAttributes } from 'svelte/elements';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import { inputBase } from '#lib/components/ui/input/index.js';
	import { cn } from '#lib/utils.js';

	type Props = Omit<HTMLSelectAttributes, 'value'> & {
		value?: string;
		options: { value: string; label: string; disabled?: boolean }[];
		invalid?: boolean;
	};
	let { value = $bindable(), options, invalid = false, class: cls, ...rest }: Props = $props();
</script>

<div class={cn('relative', cls)}>
	<select
		bind:value
		aria-invalid={invalid || undefined}
		class={cn(inputBase, 'h-8 cursor-pointer appearance-none pr-8 pl-2.5')}
		{...rest}
	>
		{#each options as o (o.value)}
			<option value={o.value} disabled={o.disabled}>{o.label}</option>
		{/each}
	</select>
	<ChevronDown
		class="pointer-events-none absolute top-1/2 right-2 size-4 -translate-y-1/2 text-text-tertiary"
		aria-hidden="true"
	/>
</div>

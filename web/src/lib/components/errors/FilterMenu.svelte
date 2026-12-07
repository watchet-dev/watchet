<script lang="ts">
	// A filter chip that opens a menu of values; the first entry clears the filter.
	import Check from '@lucide/svelte/icons/check';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { cn } from '#lib/utils.js';

	type Option = { value: string; label: string };
	type Props = { value?: string; allLabel: string; options: Option[] };
	let { value = $bindable(), allLabel, options }: Props = $props();

	const current = $derived(options.find((o) => o.value === value)?.label ?? allLabel);
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger
		class={cn(
			buttonVariants({ variant: 'outline', size: 'default' }),
			value && 'text-text-primary'
		)}
	>
		<span class="max-w-40 truncate">{current}</span>
		<ChevronDown class="size-3.5 text-text-tertiary" />
	</DropdownMenu.Trigger>
	<DropdownMenu.Content class="max-h-72 overflow-y-auto" align="start" sideOffset={4}>
		{#each [{ value: '', label: allLabel }, ...options] as o (o.value)}
			<DropdownMenu.Item onSelect={() => (value = o.value || undefined)}>
				<span class="min-w-0 flex-1 truncate">{o.label}</span>
				{#if (value ?? '') === o.value}<Check class="size-4 text-brand-blue" />{/if}
			</DropdownMenu.Item>
		{/each}
	</DropdownMenu.Content>
</DropdownMenu.Root>

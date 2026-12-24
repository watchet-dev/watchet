<script lang="ts">
	// The borderless search field on top of the list: a 16 px search icon, `line` under it.
	import { Command as CommandPrimitive } from 'bits-ui';
	import SearchIcon from '@lucide/svelte/icons/search';
	import { cn } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		value = $bindable(''),
		class: className,
		...restProps
	}: CommandPrimitive.InputProps = $props();
</script>

<div class="flex h-9 shrink-0 items-center gap-2 border-b border-line px-3">
	<SearchIcon class="size-4 shrink-0 text-text-tertiary" aria-hidden="true" />
	<CommandPrimitive.Input
		bind:ref
		bind:value
		data-slot="command-input"
		class={cn(
			'h-full w-full min-w-0 bg-transparent text-[0.8125rem] outline-none placeholder:text-text-muted',
			className
		)}
		{...restProps}
	/>
</div>

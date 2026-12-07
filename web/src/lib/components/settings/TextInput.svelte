<script lang="ts">
	// Input per DESIGN.md "Form controls": 32 px, canvas fill, danger edge on error.
	import type { HTMLInputAttributes } from 'svelte/elements';
	import { cn } from '#lib/utils.js';

	type Props = Omit<HTMLInputAttributes, 'value'> & {
		value?: string | number | null;
		invalid?: boolean;
		mono?: boolean;
	};
	let {
		value = $bindable(),
		invalid = false,
		mono = false,
		class: klass,
		...rest
	}: Props = $props();
</script>

<input
	bind:value
	aria-invalid={invalid || undefined}
	class={cn(
		'h-8 w-full rounded-md border border-border-strong bg-canvas px-2.5 text-sm text-text-primary tabular-nums placeholder:text-text-muted hover:border-border-hover focus:border-focus-ring focus:ring-3 focus:ring-focus-halo focus:outline-none disabled:opacity-40',
		invalid && 'border-danger hover:border-danger focus:border-danger focus:ring-danger-halo',
		mono && 'font-mono text-[13px]',
		klass
	)}
	{...rest}
/>

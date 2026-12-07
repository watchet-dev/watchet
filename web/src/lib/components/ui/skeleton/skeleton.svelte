<script lang="ts">
	// docs/design/app.md "Loading": fill-hover blocks with a slow fade, shown only after 300 ms so
	// fast answers do not flash.
	import { cn, type WithElementRef, type WithoutChildren } from '#lib/utils.js';
	import type { HTMLAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		...restProps
	}: WithoutChildren<WithElementRef<HTMLAttributes<HTMLDivElement>>> = $props();

	let shown = $state(false);
	$effect(() => {
		const id = setTimeout(() => (shown = true), 300);
		return () => clearTimeout(id);
	});
</script>

<div
	bind:this={ref}
	data-slot="skeleton"
	aria-hidden="true"
	class={cn(
		'rounded-sm bg-fill-hover',
		shown ? 'animate-pulse motion-reduce:animate-none' : 'invisible',
		className
	)}
	{...restProps}
></div>

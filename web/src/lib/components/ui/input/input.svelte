<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLInputAttributes, HTMLInputTypeAttribute } from 'svelte/elements';
	import { inputClass } from './variants.js';

	type InputType = Exclude<HTMLInputTypeAttribute, 'file'>;

	// svelte/elements types `value` as any; the app binds strings and numbers only.
	type Props = WithElementRef<
		Omit<HTMLInputAttributes, 'type' | 'value'> & {
			value?: string | number | null;
			/** JetBrains Mono for URLs, tokens, ids. */
			mono?: boolean;
		} & ({ type: 'file'; files?: FileList | null } | { type?: InputType; files?: undefined })
	>;

	let {
		ref = $bindable(null),
		value = $bindable(),
		type,
		files = $bindable(),
		mono = false,
		class: className,
		'data-slot': dataSlot = 'input',
		...restProps
	}: Props = $props();

	const cls = $derived(
		cn(
			inputClass,
			'tabular-nums file:mr-2 file:border-0 file:bg-transparent file:text-[0.8125rem] file:font-semibold file:text-text-primary',
			mono && 'font-mono text-[0.8125rem]',
			className
		)
	);
</script>

{#if type === 'file'}
	<input
		bind:this={ref}
		data-slot={dataSlot}
		class={cls}
		type="file"
		bind:files
		bind:value
		{...restProps}
	/>
{:else}
	<input bind:this={ref} data-slot={dataSlot} class={cls} {type} bind:value {...restProps} />
{/if}

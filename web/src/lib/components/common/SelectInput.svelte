<script lang="ts">
	// A single-choice select over a fixed option list, built on ui/select (DESIGN.md "Select"). It
	// replaces the native <select>, which eslint forbids (svelte/no-restricted-html-elements). An
	// option may carry an empty value ("all", "any"): the trigger shows its label like any other.
	import * as Select from '#lib/components/ui/select/index.js';

	type Option = { value: string; label: string; disabled?: boolean };
	type Props = {
		value?: string;
		options: Option[];
		id?: string;
		class?: string;
		invalid?: boolean;
		disabled?: boolean;
		required?: boolean;
		'aria-label'?: string;
		onchange?: (value: string) => void;
	};
	let {
		value = $bindable(''),
		options,
		id,
		class: cls,
		invalid = false,
		disabled = false,
		required = false,
		'aria-label': ariaLabel,
		onchange
	}: Props = $props();

	const selected = $derived(options.find((o) => o.value === value));
</script>

<Select.Root
	type="single"
	bind:value={
		() => value,
		(v: string) => {
			if (v === value) return;
			value = v;
			onchange?.(v);
		}
	}
	{disabled}
	{required}
>
	<Select.Trigger
		{id}
		class={cls ?? 'w-full'}
		aria-label={ariaLabel}
		aria-invalid={invalid || undefined}
		data-placeholder={selected?.disabled ? '' : undefined}
	>
		{selected?.label ?? ''}
	</Select.Trigger>
	<Select.Content>
		{#each options as o (o.value)}
			{#if !o.disabled}<Select.Item value={o.value} label={o.label} />{/if}
		{/each}
	</Select.Content>
</Select.Root>

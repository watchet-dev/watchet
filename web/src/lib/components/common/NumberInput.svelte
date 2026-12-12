<script lang="ts">
	// A number field (DESIGN.md "Number input"): the input's look, the unit inside the field on the
	// right and a slim column of step buttons that shows on hover and focus. The native spinner is
	// hidden; the buttons step by `step` (1 when it is "any") within min and max (utils/stepper.ts).
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import ChevronUp from '@lucide/svelte/icons/chevron-up';
	import type { HTMLInputAttributes } from 'svelte/elements';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { stepValue } from '#lib/utils/stepper.js';

	type Props = Omit<HTMLInputAttributes, 'type' | 'value' | 'min' | 'max' | 'step'> & {
		value?: number | null;
		unit?: string;
		min?: number | string;
		max?: number | string;
		step?: number | string;
	};
	let {
		value = $bindable(),
		unit,
		min,
		max,
		step,
		disabled,
		class: cls,
		...rest
	}: Props = $props();

	const toNum = (v: number | string | undefined) =>
		v == null || v === '' || v === 'any' ? undefined : Number(v);
	const lo = $derived(toNum(min));
	const hi = $derived(toNum(max));
	const by = $derived(toNum(step) ?? 1);

	function handleStep(dir: 1 | -1) {
		value = stepValue(value, dir, by, lo, hi);
	}

	const btn =
		'flex flex-1 cursor-pointer items-center justify-center text-text-muted transition-colors duration-100 hover:bg-fill-hover hover:text-text-primary disabled:cursor-not-allowed disabled:opacity-40';
</script>

<div
	class={cn(
		'group/num relative flex h-8 w-full min-w-0 items-stretch overflow-hidden rounded-sm border border-border-strong bg-canvas text-sm transition-colors duration-100 focus-within:border-focus-ring focus-within:shadow-[0_0_0_3px_var(--color-focus-halo)] hover:border-border-hover has-aria-invalid:border-danger has-aria-invalid:focus-within:shadow-[0_0_0_3px_var(--color-danger-halo)]',
		disabled && 'pointer-events-none opacity-40',
		cls
	)}
>
	<input
		type="number"
		bind:value
		min={lo}
		max={hi}
		step={step ?? 1}
		{disabled}
		class="min-w-0 flex-1 [appearance:textfield] bg-transparent pl-2.5 text-text-primary tabular-nums outline-none placeholder:text-text-muted focus-visible:outline-none [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
		{...rest}
	/>
	{#if unit}<span
			class="flex shrink-0 items-center pr-2 pl-1 text-xs text-text-tertiary select-none"
		>
			{unit}
		</span>{/if}
	<div
		class="flex w-5 shrink-0 flex-col border-l border-border-default opacity-0 transition-opacity duration-150 group-focus-within/num:opacity-100 group-hover/num:opacity-100"
	>
		<button
			type="button"
			tabindex="-1"
			class={cn(btn, 'border-b border-border-default')}
			aria-label={t('common.increase')}
			disabled={disabled || (hi != null && value != null && value >= hi)}
			onclick={() => handleStep(1)}
		>
			<ChevronUp class="size-3" />
		</button>
		<button
			type="button"
			tabindex="-1"
			class={btn}
			aria-label={t('common.decrease')}
			disabled={disabled || (lo != null && value != null && value <= lo)}
			onclick={() => handleStep(-1)}
		>
			<ChevronDown class="size-3" />
		</button>
	</div>
</div>

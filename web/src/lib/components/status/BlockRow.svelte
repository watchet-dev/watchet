<script lang="ts">
	// One block of the page's form: the object, the name visitors read, a server's values, its place.
	import ArrowDown from '@lucide/svelte/icons/arrow-down';
	import ArrowUp from '@lucide/svelte/icons/arrow-up';
	import X from '@lucide/svelte/icons/x';
	import type { StatusItem } from '#lib/api/types/status.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { METRICS, shownName } from './form.js';
	import { kindIcon } from './kinds.js';

	type Props = {
		item: StatusItem;
		first: boolean;
		last: boolean;
		onmove: (step: 1 | -1) => void;
		onremove: () => void;
	};
	let { item = $bindable(), first, last, onmove, onremove }: Props = $props();
	const Icon = $derived(kindIcon[item.kind]);
	const toggle = (m: (typeof METRICS)[number]) =>
		(item.metrics = item.metrics.includes(m)
			? item.metrics.filter((x) => x !== m)
			: [...item.metrics, m]);
</script>

{#snippet act(Glyph: typeof X, text: string, disabled: boolean, onclick: () => void)}
	<Button
		type="button"
		variant="ghost"
		size="icon-sm"
		title={text}
		aria-label="{text}: {item.name}"
		{disabled}
		{onclick}
	>
		<Glyph />
	</Button>
{/snippet}

<li class="flex flex-col gap-2 border-b border-border-subtle p-3 last:border-b-0">
	<div class="flex items-center gap-2">
		<Icon
			class="size-4 shrink-0 text-text-tertiary"
			aria-label={t(`status.kind.${item.kind}`)}
			role="img"
		/>
		<span class="min-w-0 flex-1 truncate text-sm font-medium" title={item.name}>{item.name}</span>
		<div class="flex shrink-0 gap-0.5">
			{@render act(ArrowUp, t('status.form.up'), first, () => onmove(-1))}
			{@render act(ArrowDown, t('status.form.down'), last, () => onmove(1))}
			{@render act(X, t('status.form.remove'), false, onremove)}
		</div>
	</div>
	<Input
		maxlength={80}
		aria-label="{t('status.form.public_name')}: {item.name}"
		placeholder={t('status.form.public_name')}
		bind:value={item.public_name}
	/>
	{#if item.kind === 'server'}
		<div
			class="flex flex-wrap items-center gap-1.5"
			role="group"
			aria-label={t('status.form.metrics')}
		>
			{#each METRICS as m (m)}
				{@const on = item.metrics.includes(m)}
				<Button
					type="button"
					size="xs"
					variant={on ? 'default' : 'outline'}
					aria-pressed={on}
					onclick={() => toggle(m)}
				>
					{t(`status.metric.${m}`)}
				</Button>
			{/each}
		</div>
	{/if}
	<p class="text-xs break-words text-text-tertiary">
		{t('status.form.shown_as', { name: shownName(item) })}
	</p>
</li>

<script lang="ts">
	// Filter row: search, status segments with counts, the periods of the uptime bars and the
	// sparklines, sort (the API's two sorts).
	import Search from '@lucide/svelte/icons/search';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { FILTERS, isFilter, type StatusFilter } from './list.js';
	import { BAR_RANGES, TREND_RANGES, type BarRange, type TrendRange } from './periods.js';

	type Props = {
		q: string;
		status: StatusFilter;
		sort: 'name' | 'status';
		bars: BarRange;
		trend: TrendRange;
		counts: Record<StatusFilter, number>;
	};
	let {
		q = $bindable(),
		status = $bindable(),
		sort = $bindable(),
		bars = $bindable(),
		trend = $bindable(),
		counts
	}: Props = $props();
	const label = (r: string) => t(`sites.period.${r}`);
</script>

{#snippet picker(
	id: string,
	text: string,
	value: string,
	items: readonly string[],
	set: (v: string) => void
)}
	<span {id} class="whitespace-nowrap">{text}</span>
	<Select.Root type="single" bind:value={() => value, set}>
		<Select.Trigger aria-labelledby={id}>{label(value)}</Select.Trigger>
		<Select.Content>
			{#each items as r (r)}<Select.Item value={r} label={label(r)} />{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

<div class="flex items-center gap-3">
	<div class="relative w-60">
		<Search
			class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-text-muted"
		/>
		<Input
			class="pl-8"
			type="search"
			placeholder={t('sites.filter.search')}
			aria-label={t('sites.filter.search')}
			bind:value={q}
		/>
	</div>
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		aria-label={t('sites.filter.status')}
		bind:value={
			() => status,
			(v) => {
				if (isFilter(v)) status = v;
			}
		}
	>
		{#each FILTERS as f (f)}
			{#if f === 'all' || counts[f] > 0 || status === f}
				<ToggleGroup.Item value={f}>
					{t(`sites.filter.${f}`)}
					<i class="font-mono text-[0.6875rem] font-medium text-text-muted not-italic">
						{counts[f]}
					</i>
				</ToggleGroup.Item>
			{/if}
		{/each}
	</ToggleGroup.Root>
	<div class="ml-auto flex items-center gap-2 text-[0.8125rem] text-text-tertiary">
		{@render picker('sites-bars', t('sites.period.bars'), bars, BAR_RANGES, (v) => {
			const r = BAR_RANGES.find((x) => x === v);
			if (r) bars = r;
		})}
		{@render picker('sites-trend', t('sites.period.trend'), trend, TREND_RANGES, (v) => {
			const r = TREND_RANGES.find((x) => x === v);
			if (r) trend = r;
		})}
		<span id="sites-sort" class="ml-2">{t('sites.sort.label')}</span>
		<Select.Root
			type="single"
			bind:value={
				() => sort,
				(v) => {
					if (v === 'name' || v === 'status') sort = v;
				}
			}
		>
			<Select.Trigger aria-labelledby="sites-sort">
				{t(`sites.sort.${sort}`)}
			</Select.Trigger>
			<Select.Content>
				<Select.Item value="status" label={t('sites.sort.status')} />
				<Select.Item value="name" label={t('sites.sort.name')} />
			</Select.Content>
		</Select.Root>
	</div>
</div>

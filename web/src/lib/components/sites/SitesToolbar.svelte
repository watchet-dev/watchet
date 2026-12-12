<script lang="ts">
	// Filter row: search, status segments with counts, sort (the API's two sorts).
	import Search from '@lucide/svelte/icons/search';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { FILTERS, isFilter, type StatusFilter } from './list.js';

	type Props = {
		q: string;
		status: StatusFilter;
		sort: 'name' | 'status';
		counts: Record<StatusFilter, number>;
	};
	let { q = $bindable(), status = $bindable(), sort = $bindable(), counts }: Props = $props();
</script>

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
		<span id="sites-sort">{t('sites.sort.label')}</span>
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

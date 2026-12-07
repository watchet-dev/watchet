<script lang="ts">
	// Filter row: search, status segments with counts, sort (the API's two sorts).
	import Search from '@lucide/svelte/icons/search';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { FILTERS, type StatusFilter } from './list.js';
	import { input } from './ui.js';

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
		<input
			class={input(false, 'pl-8')}
			type="search"
			placeholder={t('sites.filter.search')}
			aria-label={t('sites.filter.search')}
			bind:value={q}
		/>
	</div>
	<div
		class="inline-flex h-8 items-center rounded-lg border border-border-default bg-surface p-0.5"
		role="group"
		aria-label={t('sites.filter.status')}
	>
		{#each FILTERS as f (f)}
			{#if f === 'all' || counts[f] > 0 || status === f}
				<button
					type="button"
					aria-pressed={status === f}
					class={cn(
						'flex h-full cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-xs font-semibold text-text-tertiary hover:text-text-primary',
						status === f && 'bg-surface-selected text-text-primary'
					)}
					onclick={() => (status = f)}
				>
					{t(`sites.filter.${f}`)}
					<i class="font-mono text-[11px] font-medium text-text-muted not-italic">{counts[f]}</i>
				</button>
			{/if}
		{/each}
	</div>
	<label class="ml-auto flex items-center gap-2 text-[13px] text-text-tertiary">
		{t('sites.sort.label')}
		<select class={input(false, 'w-auto')} bind:value={sort}>
			<option value="status">{t('sites.sort.status')}</option>
			<option value="name">{t('sites.sort.name')}</option>
		</select>
	</label>
</div>

<script lang="ts">
	// Issue filters (spec 4.11): status, project (on the all-projects list), level, environment, search.
	import Search from '@lucide/svelte/icons/search';
	import { LEVELS, type Project } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import FilterMenu from './FilterMenu.svelte';
	import type { IssueFilters } from './logic.js';
	import { input } from './ui.js';

	type Props = { filters: IssueFilters; projects?: Project[]; envs: string[] };
	let { filters = $bindable(), projects, envs }: Props = $props();

	const STATUSES = ['unresolved', 'resolved', 'ignored', 'all'] as const;
	let q = $state(filters.q ?? '');

	$effect(() => {
		const v = q;
		const timer = setTimeout(() => {
			if ((filters.q ?? '') !== v) filters = { ...filters, q: v || undefined };
		}, 300);
		return () => clearTimeout(timer);
	});
</script>

<div class="flex flex-wrap items-center gap-2">
	<div class="flex h-8 items-center rounded-sm border border-border-default p-0.5" role="tablist">
		{#each STATUSES as s (s)}
			<button
				type="button"
				role="tab"
				aria-selected={filters.status === s}
				class="h-full rounded-xs px-2.5 text-sm transition-colors {filters.status === s
					? 'bg-surface-selected text-text-primary'
					: 'text-text-tertiary hover:text-text-primary'}"
				onclick={() => (filters = { ...filters, status: s })}
			>
				{t(`errors.status.${s}`)}
			</button>
		{/each}
	</div>
	{#if projects}
		<FilterMenu
			bind:value={filters.project}
			allLabel={t('errors.filter.all_projects')}
			options={projects.map((p) => ({ value: p.id, label: p.name }))}
		/>
	{/if}
	<FilterMenu
		bind:value={filters.level}
		allLabel={t('errors.filter.all_levels')}
		options={LEVELS.map((l) => ({ value: l, label: t(`errors.level.${l}`) }))}
	/>
	<FilterMenu
		bind:value={filters.environment}
		allLabel={t('errors.filter.all_envs')}
		options={envs.map((e) => ({ value: e, label: e }))}
	/>
	<div class="relative ml-auto w-72">
		<Search class="absolute top-2 left-2.5 size-4 text-text-muted" />
		<input
			type="search"
			class="{input} pl-8"
			maxlength={100}
			placeholder={t('errors.filter.search')}
			aria-label={t('errors.filter.search')}
			bind:value={q}
		/>
	</div>
</div>

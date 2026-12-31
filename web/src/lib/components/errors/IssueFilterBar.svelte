<script lang="ts">
	import Segmented from '#lib/components/common/Segmented.svelte';
	// Issue filters (spec 4.11): status, project (on the all-projects list), level, environment,
	// release, search.
	import Search from '@lucide/svelte/icons/search';
	import { LEVELS, type Project } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import FilterMenu from './FilterMenu.svelte';
	import ReleaseMenu from './ReleaseMenu.svelte';
	import type { IssueFilters } from './logic.js';
	import { Input } from '#lib/components/ui/input/index.js';

	type Props = {
		filters: IssueFilters;
		base: string;
		projectId?: string;
		projects?: Project[];
		envs: string[];
	};
	let { filters = $bindable(), base, projectId, projects, envs }: Props = $props();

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
	<Segmented
		items={STATUSES.map((s) => ({ id: s, label: t(`errors.status.${s}`) }))}
		bind:value={
			() => filters.status,
			(v: string) =>
				(filters = { ...filters, status: STATUSES.find((s) => s === v) ?? filters.status })
		}
	/>
	{#if projects}
		<FilterMenu
			bind:value={
				() => filters.project, (v: string | undefined) => (filters = { ...filters, project: v })
			}
			allLabel={t('errors.filter.all_projects')}
			options={projects.map((p) => ({ value: p.id, label: p.name }))}
		/>
	{/if}
	<FilterMenu
		bind:value={
			() => filters.level, (v: string | undefined) => (filters = { ...filters, level: v })
		}
		allLabel={t('errors.filter.all_levels')}
		options={LEVELS.map((l) => ({ value: l, label: t(`errors.level.${l}`) }))}
	/>
	<FilterMenu
		bind:value={
			() => filters.environment,
			(v: string | undefined) => (filters = { ...filters, environment: v })
		}
		allLabel={t('errors.filter.all_envs')}
		options={envs.map((e) => ({ value: e, label: e }))}
	/>
	<ReleaseMenu
		bind:value={
			() => filters.release, (v: string | undefined) => (filters = { ...filters, release: v })
		}
		{base}
		projectId={projectId ?? filters.project}
	/>
	<div class="relative ml-auto w-72">
		<Search class="absolute top-2 left-2.5 size-4 text-text-muted" />
		<Input
			type="search"
			class="pl-8"
			maxlength={100}
			placeholder={t('errors.filter.search')}
			aria-label={t('errors.filter.search')}
			bind:value={q}
		/>
	</div>
</div>

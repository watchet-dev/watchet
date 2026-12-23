<script lang="ts">
	// Errors (spec 4.11, "/errors"): stat tiles, the projects list and the issues of every
	// project. "Users affected, 24 h" needs a time series the API does not have, so it is left out.
	import Bug from '@lucide/svelte/icons/bug';
	import Plus from '@lucide/svelte/icons/plus';
	import type { PageProps } from './$types';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { ProjectDetail } from '#lib/api/types/errors.js';
	import type { Summary } from '#lib/api/types/overview.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import IssueTable from '#lib/components/errors/IssueTable.svelte';
	import NewProjectDialog from '#lib/components/errors/NewProjectDialog.svelte';
	import ProjectRow from '#lib/components/errors/ProjectRow.svelte';
	import { projectTotals } from '#lib/components/errors/logic.js';
	import { ProjectSparks } from '#lib/components/errors/projectSparks.svelte.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { card } from '#lib/components/common/styles.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatNumber } from '#lib/utils/format.js';

	let { params }: PageProps = $props();
	const slug = $derived(params.slug);
	const canWrite = $derived(auth.can(slug, 'errors.projects'));
	const canTriage = $derived(auth.can(slug, 'errors.triage'));

	const sparks = $derived(new ProjectSparks(slug));
	const projects = $derived(
		// List items carry their usage (S4-API-14), so one request serves the tiles and rows. The
		// sparklines follow each answer and do not hold the list back.
		poll(async (signal) => {
			const list = await all<ProjectDetail>(ws(slug, '/errors/projects'), {}, signal);
			void sparks.load(list, signal);
			return list;
		}, 30_000)
	);
	$effect(() => projects.start());
	// "New in 24 h" comes from the dashboard's errors tile, which counts every project at once.
	const summary = $derived(
		poll((signal) => api.get<Summary>(ws(slug, '/dashboard/summary'), { signal }), 30_000)
	);
	$effect(() => summary.start());

	const totals = $derived(projectTotals(projects.data ?? []));
	const fresh = $derived(summary.data?.errors?.new_24h);
	let creating = $state(false);
</script>

<div class="mx-auto max-w-[90rem]">
	<PageHeader title={t('errors.title')} subtitle={t('errors.subtitle')}>
		{#snippet actions()}
			{#if canWrite && projects.data?.length}
				<Button variant="outline" onclick={() => (creating = true)}>
					<Plus class="size-4" />{t('errors.new.button')}
				</Button>
			{/if}
		{/snippet}
	</PageHeader>

	{#if projects.error && !projects.data}
		<ErrorState scope="errors" error={projects.error} onretry={projects.refresh} />
	{:else if !projects.data}
		<div class="mb-5 grid grid-cols-4 gap-4" aria-busy="true">
			{#each [1, 2, 3, 4] as i (i)}<div class="{card} h-28 animate-pulse"></div>{/each}
		</div>
		<div class="{card} h-40 animate-pulse"></div>
	{:else if !projects.data.length}
		<div class="{card} flex flex-col items-center px-6 py-16 text-center">
			<Bug class="mb-3 size-6 text-text-tertiary" />
			<h2 class="font-semibold">{t('errors.empty.title')}</h2>
			<p class="mt-1 max-w-md text-sm text-text-secondary">{t('errors.empty.text')}</p>
			{#if canWrite}
				<Button class="mt-5" onclick={() => (creating = true)}>
					<Plus class="size-4" />{t('errors.empty.create')}
				</Button>
			{:else}
				<p class="mt-3 text-sm text-text-tertiary">{t('errors.empty.observer')}</p>
			{/if}
		</div>
	{:else}
		<div class="mb-5 grid grid-cols-4 gap-4">
			<StatCard
				label={t('errors.stats.unresolved')}
				value={formatNumber(totals.unresolved)}
				tone={totals.unresolved ? 'danger' : undefined}
				note={tn('errors.stats.in_projects', totals.withOpen)}
			/>
			<StatCard
				label={t('errors.stats.new')}
				value={fresh == null ? '—' : formatNumber(fresh)}
				tone={fresh ? 'danger' : undefined}
				note={t('errors.stats.new_note')}
			/>
			<StatCard
				label={t('errors.stats.events')}
				value={formatNumber(totals.events)}
				note={t('errors.stats.on_disk', { size: formatBytes(totals.bytes) })}
			/>
			<StatCard
				label={t('errors.stats.projects')}
				value={formatNumber(projects.data.length)}
				note={totals.paused
					? tn('errors.stats.paused', totals.paused)
					: t('errors.stats.all_receiving')}
			/>
		</div>

		<section class="{card} mb-5 overflow-hidden">
			<header class="flex items-center gap-2.5 px-5 py-4">
				<h2 class="text-[0.9375rem] leading-5.5 font-semibold">{t('errors.by_project')}</h2>
				<span class="ml-auto text-xs text-text-muted">{t('errors.by_project_note')}</span>
			</header>
			{#each projects.data as p (p.id)}
				<ProjectRow
					{slug}
					project={p}
					spark={sparks.hist[p.id]}
					sparkFailed={sparks.failed}
					{canWrite}
					onchanged={projects.refresh}
				/>
			{/each}
		</section>

		<IssueTable {slug} projects={projects.data} canWrite={canTriage} />
	{/if}
</div>

<NewProjectDialog bind:open={creating} {slug} oncreated={projects.refresh} />

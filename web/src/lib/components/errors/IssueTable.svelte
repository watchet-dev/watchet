<script lang="ts">
	// Issue table with filters (kept in the URL), bulk resolve/ignore/delete, polling and the
	// "N new issues" pill (spec 4.11).
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ws } from '#lib/api/http.js';
	import type { BulkAction, Project } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import BulkBar from './BulkBar.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import { filtersFromQuery, filtersUrl } from './filters.js';
	import IssueFilterBar from './IssueFilterBar.svelte';
	import IssueRow from './IssueRow.svelte';
	import { IssueList } from './issues.svelte.js';
	import { knownEnvs, type IssueFilters } from './logic.js';
	import { Sparks } from './sparks.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { card } from '#lib/components/common/styles.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = { slug: string; projectId?: string; projects: Project[]; canWrite: boolean };
	let { slug, projectId, projects, canWrite }: Props = $props();

	const base = $derived(ws(slug, '/errors'));
	const filters = $derived(filtersFromQuery(page.url.searchParams));
	const setFilters = (f: IssueFilters) =>
		goto(filtersUrl(page.url, f), { replace: true, reset: false });
	const list = $derived(new IssueList(base, { ...filters, project: projectId ?? filters.project }));
	const sparks = $derived(new Sparks(() => base));
	let selected = $state<string[]>([]);
	let bulkError = $state('');
	let bulkBusy = $state(false);

	$effect(() => list.res.start());
	$effect(() => sparks.want(list.rows));
	$effect(() => () => sparks.stop());
	$effect(() => {
		void list;
		selected = [];
	});

	const names = $derived(new Map(projects.map((p) => [p.id, p.name])));
	const envs = $derived(knownEnvs(list.rows, filters.environment));
	const allOn = $derived(list.rows.length > 0 && selected.length === list.rows.length);

	async function runBulk(action: BulkAction) {
		bulkBusy = true;
		bulkError = '';
		try {
			await list.bulk(selected, action);
			selected = [];
		} catch (e) {
			// An issue that is gone would fail every retry of the selection.
			selected = selected.filter((id) => list.rows.some((i) => i.id === id));
			throw e;
		} finally {
			bulkBusy = false;
		}
	}
	const handleBulk = (action: BulkAction) =>
		void runBulk(action).catch((e: unknown) => (bulkError = errorMessage(e, 'errors')));
	const toggle = (id: string, on: boolean) =>
		(selected = on ? [...selected, id] : selected.filter((x) => x !== id));
</script>

<section class="space-y-3">
	<IssueFilterBar
		bind:filters={() => filters, setFilters}
		{base}
		{projectId}
		projects={projectId ? undefined : projects}
		{envs}
	/>

	{#if selected.length}
		<BulkBar
			count={selected.length}
			busy={bulkBusy}
			error={bulkError}
			onaction={handleBulk}
			ondelete={() => runBulk('delete')}
		/>
	{/if}

	{#if list.newCount}
		<div class="flex justify-center">
			<Button variant="outline" size="sm" class="rounded-full" onclick={() => list.show()}>
				{tn('errors.table.new', list.newCount)}
			</Button>
		</div>
	{/if}

	{#if list.res.error && !list.rows.length}
		<ErrorState scope="errors" error={list.res.error} onretry={list.res.refresh} />
	{:else if list.res.loading && !list.rows.length}
		<div class="{card} space-y-3 p-4" aria-busy="true">
			{#each [1, 2, 3, 4] as i (i)}<div class="h-10 animate-pulse rounded-md bg-track"></div>{/each}
		</div>
	{:else if !list.rows.length}
		<div class="{card} px-6 py-12 text-center text-sm text-text-secondary">
			{filters.q || filters.level || filters.environment || filters.release
				? t('errors.table.empty_filtered')
				: t(`errors.table.empty.${filters.status}`)}
		</div>
	{:else}
		<div class="{card} overflow-hidden">
			<Table.Root class="table-fixed">
				<Table.Header>
					<Table.Row>
						{#if canWrite}
							<Table.Head class="w-12">
								<Checkbox
									aria-label={t('errors.table.select_all')}
									checked={allOn}
									onCheckedChange={(v: boolean) => (selected = v ? list.rows.map((i) => i.id) : [])}
								/>
							</Table.Head>
						{/if}
						<Table.Head class="w-7 pr-0">
							<span class="sr-only">{t('errors.table.level')}</span>
						</Table.Head>
						<Table.Head>{t('errors.table.issue')}</Table.Head>
						<Table.Head class="w-24 text-right">{t('errors.table.events')}</Table.Head>
						<Table.Head class="w-20 text-right">{t('errors.table.users')}</Table.Head>
						<Table.Head class="w-44">{t('errors.table.last24')}</Table.Head>
						<Table.Head class="w-28 text-right">{t('errors.table.first_seen')}</Table.Head>
						<Table.Head class="w-28 text-right">{t('errors.table.last_seen')}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each list.rows as issue (issue.id)}
						<IssueRow
							{slug}
							{issue}
							project={projectId ? undefined : names.get(issue.project_id)}
							spark={sparks.hist[issue.id]}
							selectable={canWrite}
							selected={selected.includes(issue.id)}
							onselect={(on: boolean) => toggle(issue.id, on)}
						/>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>
		{#if list.cursor}
			<div class="flex items-center justify-center gap-3">
				<Button variant="outline" disabled={list.loadingMore} onclick={() => list.more()}>
					{t('errors.table.more')}
				</Button>
				{#if list.moreError}<span class="text-sm text-danger">
						{errorMessage(list.moreError, 'errors')}
					</span>{/if}
			</div>
		{/if}
	{/if}
</section>

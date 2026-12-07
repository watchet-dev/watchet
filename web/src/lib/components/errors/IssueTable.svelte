<script lang="ts">
	// Issue table with filters, bulk resolve/ignore, polling and "N new issues — show" (spec 4.11).
	import { ws } from '#lib/api/http.js';
	import type { BulkAction, Project } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import BulkBar from './BulkBar.svelte';
	import ErrorState from './ErrorState.svelte';
	import { errText } from './format.js';
	import IssueFilterBar from './IssueFilterBar.svelte';
	import IssueRow from './IssueRow.svelte';
	import { IssueList } from './issues.svelte.js';
	import { knownEnvs, type IssueFilters } from './logic.js';
	import { Sparks } from './sparks.svelte.js';
	import { btn, card } from './ui.js';

	type Props = { slug: string; projectId?: string; projects: Project[]; canWrite: boolean };
	let { slug, projectId, projects, canWrite }: Props = $props();

	const base = $derived(ws(slug, '/errors'));
	let filters = $state<IssueFilters>({ status: 'unresolved' });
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

	async function handleBulk(action: BulkAction) {
		bulkBusy = true;
		bulkError = '';
		try {
			await list.bulk(selected.slice(0, 100), action);
			selected = [];
		} catch (e) {
			bulkError = errText(e);
		} finally {
			bulkBusy = false;
		}
	}
	const toggle = (id: string, on: boolean) =>
		(selected = on ? [...selected, id] : selected.filter((x) => x !== id));
</script>

<section class="space-y-3">
	<IssueFilterBar bind:filters projects={projectId ? undefined : projects} {envs} />

	{#if selected.length}
		<BulkBar count={selected.length} busy={bulkBusy} error={bulkError} onaction={handleBulk} />
	{/if}

	{#if list.newCount}
		<div class="flex justify-center">
			<button class={btn('secondary', 'sm', 'rounded-full')} onclick={() => list.show()}>
				{tn('errors.table.new', list.newCount)}
			</button>
		</div>
	{/if}

	{#if list.res.error && !list.rows.length}
		<ErrorState error={list.res.error} onretry={list.res.refresh} />
	{:else if list.res.loading && !list.rows.length}
		<div class="{card} space-y-3 p-4" aria-busy="true">
			{#each [1, 2, 3, 4] as i (i)}<div class="h-10 animate-pulse rounded-md bg-track"></div>{/each}
		</div>
	{:else if !list.rows.length}
		<div class="{card} px-6 py-12 text-center text-sm text-text-secondary">
			{filters.q || filters.level || filters.environment
				? t('errors.table.empty_filtered')
				: t(`errors.table.empty.${filters.status}`)}
		</div>
	{:else}
		<div class="{card} overflow-hidden">
			<table class="w-full text-sm">
				<thead class="text-left text-xs text-text-tertiary">
					<tr>
						{#if canWrite}
							<th class="w-10 pl-4">
								<input
									type="checkbox"
									class="size-4 cursor-pointer accent-brand-blue"
									aria-label={t('errors.table.select_all')}
									checked={allOn}
									onchange={(e) =>
										(selected = e.currentTarget.checked ? list.rows.map((i) => i.id) : [])}
								/>
							</th>
						{/if}
						<th class="py-2.5 pl-6 font-medium">{t('errors.table.issue')}</th>
						<th class="px-3 text-right font-medium">{t('errors.table.events')}</th>
						<th class="px-3 text-right font-medium">{t('errors.table.users')}</th>
						<th class="px-3 font-medium">{t('errors.table.last24')}</th>
						<th class="px-3 text-right font-medium">{t('errors.table.last_seen')}</th>
						<th class="pr-4 text-right font-medium">{t('errors.table.status')}</th>
					</tr>
				</thead>
				<tbody>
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
				</tbody>
			</table>
		</div>
		{#if list.cursor}
			<div class="flex items-center justify-center gap-3">
				<button class={btn('secondary')} disabled={list.loadingMore} onclick={() => list.more()}>
					{t('errors.table.more')}
				</button>
				{#if list.moreError}<span class="text-sm text-danger">{errText(list.moreError)}</span>{/if}
			</div>
		{/if}
	{/if}
</section>

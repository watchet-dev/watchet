<script lang="ts">
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Play from '@lucide/svelte/icons/play';
	import { page } from '$app/state';
	import { ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Job, Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { getJob, jobSnapshotsPath, runsPath } from '#lib/components/backups/data.js';
	import JobEditSheet from '#lib/components/backups/JobEditSheet.svelte';
	import { useJobActions } from '#lib/components/backups/jobActions.svelte.js';
	import JobSummary from '#lib/components/backups/JobSummary.svelte';
	import LoadError from '#lib/components/backups/LoadError.svelte';
	import Notice from '#lib/components/backups/Notice.svelte';
	import PageHeader from '#lib/components/backups/PageHeader.svelte';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import RunTable from '#lib/components/backups/RunTable.svelte';
	import Skeleton from '#lib/components/backups/Skeleton.svelte';
	import SnapshotList from '#lib/components/backups/SnapshotList.svelte';
	import Toggle from '#lib/components/backups/Toggle.svelte';
	import { btn, card } from '#lib/components/backups/ui.js';

	const slug = $derived(page.params.slug ?? '');
	const id = $derived(page.params.jobId ?? '');
	const canWrite = $derived(auth.role(slug) === 'developer');

	const res = poll((signal) => getJob(slug, id, signal), 15_000);
	$effect(() => res.start());
	const runs = new Paged<Run>(() => runsPath(slug, id));
	$effect(() => {
		void runs.reload();
		return runs.stop;
	});

	const job = $derived(res.data);
	// A run started or finished: reload the first page of runs.
	let seen = '';
	$effect(() => {
		if (!job) return;
		const mark = `${job.active_run_id}|${job.last_run_ms}`;
		if (seen && mark !== seen) void runs.reload();
		seen = mark;
	});

	let tab = $state<'runs' | 'snapshots'>('runs');
	let editing = $state<Job | null>(null);
	let notice = $state<{ text: string; ok: boolean; at: number } | null>(null);
	const refresh = () => void res.refresh();
	const actions = useJobActions(
		() => slug,
		refresh,
		(text, ok) => (notice = { text, ok, at: Date.now() })
	);
</script>

{#snippet back()}
	<a
		href={ws(slug, '/backups')}
		class="inline-flex items-center gap-1 text-[13px] text-text-tertiary hover:text-text-primary"
	>
		<ArrowLeft class="size-3.5" />{t('nav.backups')}
	</a>
{/snippet}

{#if res.error && !job}
	<PageHeader title={t('nav.backups')} {back} />
	<LoadError error={res.error} onRetry={res.refresh} />
{:else if !job}
	<Skeleton rows={3} />
{:else}
	<PageHeader
		title={job.source.name}
		subtitle={t('backups.job.subtitle', {
			server: job.server_name,
			type: t(`backups.type.${job.source.type}`)
		})}
		{back}
	>
		{#if canWrite}
			<Toggle
				checked={job.enabled}
				disabled={actions.busy || (!job.enabled && !job.source.present)}
				label={job.enabled ? t('backups.disable') : t('backups.enable')}
				onChange={(v: boolean) => actions.setEnabled(job, v)}
			/>
			<span class="mr-2 text-[13px] text-text-secondary">
				{job.enabled ? t('backups.enabled') : t('backups.disabled')}
			</span>
			<button type="button" class={btn.secondary} onclick={() => (editing = $state.snapshot(job))}>
				<Pencil class="size-3.5" />{t('common.edit')}
			</button>
			<button
				type="button"
				class={btn.primary}
				disabled={actions.running || !!job.active_run_id || !job.source.present}
				onclick={() => actions.run(job)}
			>
				<Play class="size-3.5" />{job.active_run_id ? t('backups.running') : t('backups.run_now')}
			</button>
		{/if}
	</PageHeader>
	<Notice {notice} />
	{#if res.error}<div class="mb-4"><LoadError error={res.error} onRetry={res.refresh} /></div>{/if}
	<JobSummary {slug} {job} {canWrite} onChanged={refresh} />

	<div class="{card} overflow-hidden">
		<div class="flex gap-1 border-b border-border-subtle px-3" role="tablist">
			{#each ['runs', 'snapshots'] as const as k (k)}
				<button
					type="button"
					role="tab"
					aria-selected={tab === k}
					class="-mb-px border-b-2 px-3 py-3 text-sm font-medium {tab === k
						? 'border-text-primary text-text-primary'
						: 'border-transparent text-text-tertiary hover:text-text-primary'}"
					onclick={() => (tab = k)}
				>
					{t(`backups.tab.${k}`)}
				</button>
			{/each}
		</div>
		{#if tab === 'runs'}
			<RunTable list={runs} />
		{:else}
			<SnapshotList {slug} path={jobSnapshotsPath(slug, id)} canRestore={canWrite} />
		{/if}
	</div>
{/if}

{#if editing}
	<JobEditSheet {slug} job={editing} onClose={() => (editing = null)} onSaved={refresh} />
{/if}

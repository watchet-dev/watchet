<script lang="ts">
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
	import { jobView, type JobTab } from '#lib/components/backups/links.js';
	import { jobName } from '#lib/components/backups/format.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import RunTable from '#lib/components/backups/RunTable.svelte';
	import Skeleton from '#lib/components/backups/Skeleton.svelte';
	import SnapshotList from '#lib/components/backups/SnapshotList.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { card } from '#lib/components/common/styles.js';

	const slug = $derived(page.params.slug ?? '');
	const id = $derived(page.params.jobId ?? '');
	const canWrite = $derived(auth.can(slug, 'backups.manage'));
	const canRestore = $derived(auth.can(slug, 'backups.restore'));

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

	// `?tab=snapshots&snapshot=<id>` (a run's snapshot link) opens Snapshots and marks that snapshot.
	const view = $derived(jobView(page.url.searchParams));
	let tab = $derived<JobTab>(view.tab);
	let editing = $state<Job | null>(null);
	const refresh = () => void res.refresh();
	const jobActions = useJobActions(
		() => slug,
		refresh,
		(text, ok) => (ok ? toast.success(text) : toast.error(text))
	);
</script>

{#if res.error && !job}
	<PageHeader title={t('nav.backups')} backHref={ws(slug, '/backups')} />
	<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
{:else if !job}
	<Skeleton rows={3} />
{:else}
	<PageHeader
		title={jobName(job)}
		subtitle={(job.label != null ? `${job.source.name} · ` : '') +
			t('backups.job.subtitle', {
				server: job.server_name,
				type: t(`backups.type.${job.source.type}`)
			})}
		backHref={ws(slug, '/backups')}
	>
		{#snippet actions()}
			{#if canWrite}
				<Switch
					checked={job.enabled}
					disabled={jobActions.busy || (!job.enabled && !job.source.present)}
					aria-label={job.enabled ? t('backups.disable') : t('backups.enable')}
					onCheckedChange={(v: boolean) => jobActions.setEnabled(job, v)}
				/>
				<span class="mr-2 text-[0.8125rem] text-text-secondary">
					{job.enabled ? t('backups.enabled') : t('backups.disabled')}
				</span>
				<Button variant="outline" onclick={() => (editing = $state.snapshot(job))}>
					<Pencil class="size-3.5" />{t('common.edit')}
				</Button>
				<Button
					disabled={jobActions.running || !!job.active_run_id || !job.source.present}
					onclick={() => jobActions.run(job)}
				>
					<Play class="size-3.5" />{job.active_run_id ? t('backups.running') : t('backups.run_now')}
				</Button>
			{/if}
		{/snippet}
	</PageHeader>
	{#if res.error}<div class="mb-4">
			<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
		</div>{/if}
	<JobSummary {slug} {job} {canWrite} onChanged={refresh} />

	<div class="{card} overflow-hidden">
		<Tabs
			tabs={[
				{ id: 'runs', label: t('backups.tab.runs') },
				{ id: 'snapshots', label: t('backups.tab.snapshots') }
			]}
			bind:active={() => tab, (v: string) => (tab = v === 'snapshots' ? 'snapshots' : 'runs')}
			param="tab"
			class="px-5"
		/>
		{#if tab === 'runs'}
			<RunTable {slug} list={runs} />
		{:else}
			<SnapshotList {slug} path={jobSnapshotsPath(slug, id)} {canRestore} marked={view.snapshot} />
		{/if}
	</div>
{/if}

{#if editing}
	<JobEditSheet {slug} job={editing} onClose={() => (editing = null)} onSaved={refresh} />
{/if}

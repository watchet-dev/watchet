<script lang="ts">
	import Plus from '@lucide/svelte/icons/plus';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Job, JobFilter, Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import BackupStats from '#lib/components/backups/BackupStats.svelte';
	import BackupsTable from '#lib/components/backups/BackupsTable.svelte';
	import BackupsToolbar from '#lib/components/backups/BackupsToolbar.svelte';
	import { groupByServer, loadOverview } from '#lib/components/backups/data.js';
	import { countByStatus, filterGroups, isJobFilter } from '#lib/components/backups/filters.js';
	import JobEditSheet from '#lib/components/backups/JobEditSheet.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import RepoSheet from '#lib/components/backups/RepoSheet.svelte';
	import SetupGuide from '#lib/components/backups/SetupGuide.svelte';
	import Skeleton from '#lib/components/backups/Skeleton.svelte';
	import StorageCard from '#lib/components/backups/StorageCard.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'backups.manage'));

	const res = poll((signal) => loadOverview(slug, signal), 30_000);
	$effect(() => res.start());

	const groups = $derived(res.data ? groupByServer(res.data) : []);
	// `?status=` and `?server=` (a server id) filter the jobs; the stat cards keep counting all of them.
	const statusParam = $derived(page.url.searchParams.get('status'));
	const status = $derived<JobFilter>(isJobFilter(statusParam) ? statusParam : 'all');
	const serverParam = $derived(page.url.searchParams.get('server') ?? '');
	const server = $derived(groups.some((g) => g.serverId === serverParam) ? serverParam : '');
	const shown = $derived(filterGroups(groups, status, server));
	const counts = $derived(countByStatus(groups, server));

	function setFilter(s: JobFilter, srv: string) {
		const u = new URL(page.url.href);
		if (s === 'all') u.searchParams.delete('status');
		else u.searchParams.set('status', s);
		if (srv) u.searchParams.set('server', srv);
		else u.searchParams.delete('server');
		void goto(u, { replace: true, reset: false });
	}
	let editing = $state<Job | null>(null);
	let repoId = $state<string | null>(page.url.searchParams.get('repo'));
	const repo = $derived<Repo | undefined>(res.data?.repos.find((r) => r.id === repoId));
	let setup = $state(false);

	const actions = {
		onChanged: () => void res.refresh(),
		onNotice: (text: string, ok: boolean) => (ok ? toast.success(text) : toast.error(text))
	};
</script>

<PageHeader title={t('nav.backups')} subtitle={t('backups.subtitle')}>
	{#snippet actions()}
		{#if canWrite}
			<Button onclick={() => (setup = true)}>
				<Plus class="size-3.5" />{t('backups.setup.button')}
			</Button>
		{/if}
	{/snippet}
</PageHeader>

{#if res.error && !res.data}
	<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<Skeleton stats />
{:else}
	{#if res.error}<div class="mb-4">
			<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
		</div>{/if}
	<StorageCard {slug} {canWrite} onChanged={actions.onChanged} />
	<BackupStats jobs={res.data.jobs} runs={res.data.runs} storage={res.data.storage} />
	{#if groups.length}
		<BackupsToolbar
			{status}
			{server}
			servers={groups.map((g) => ({ id: g.serverId, name: g.serverName }))}
			{counts}
			onChange={setFilter}
		/>
	{/if}
	{#if shown.length}
		<BackupsTable
			{slug}
			groups={shown}
			runs={res.data.runs}
			{canWrite}
			onEdit={(j: Job) => (editing = $state.snapshot(j))}
			onRepo={(r: Repo) => (repoId = r.id)}
			{actions}
		/>
	{:else if groups.length}
		<div class="rounded-xl border border-border-subtle bg-surface px-6 py-10 text-center">
			<p class="font-medium text-text-primary">{t('backups.filter.empty')}</p>
			<Button variant="link" onclick={() => setFilter('all', '')}>
				{t('backups.filter.clear')}
			</Button>
		</div>
	{:else}
		<div class="rounded-xl border border-border-subtle bg-surface px-6 py-10 text-center">
			<p class="font-medium text-text-primary">{t('backups.empty.title')}</p>
			<p class="mt-1 text-sm text-text-secondary">{t('backups.empty.no_servers')}</p>
		</div>
	{/if}
{/if}

{#if editing}
	<JobEditSheet {slug} job={editing} onClose={() => (editing = null)} onSaved={actions.onChanged} />
{/if}
{#if repo && res.data}
	<RepoSheet
		{slug}
		{repo}
		limitBytes={res.data.storage.limit_bytes}
		{canWrite}
		onClose={() => (repoId = null)}
		onChanged={actions.onChanged}
	/>
{/if}
{#if setup}
	<Modal bind:open={setup} size="xl" title={t('backups.setup.title')}>
		<SetupGuide />
	</Modal>
{/if}

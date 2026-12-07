<script lang="ts">
	import Plus from '@lucide/svelte/icons/plus';
	import { page } from '$app/state';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Job, Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import BackupStats from '#lib/components/backups/BackupStats.svelte';
	import BackupsTable from '#lib/components/backups/BackupsTable.svelte';
	import { groupByServer, loadOverview } from '#lib/components/backups/data.js';
	import JobEditSheet from '#lib/components/backups/JobEditSheet.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import Notice from '#lib/components/backups/Notice.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import RepoSheet from '#lib/components/backups/RepoSheet.svelte';
	import SetupGuide from '#lib/components/backups/SetupGuide.svelte';
	import Skeleton from '#lib/components/backups/Skeleton.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.role(slug) === 'developer');

	const res = poll((signal) => loadOverview(slug, signal), 30_000);
	$effect(() => res.start());

	const groups = $derived(res.data ? groupByServer(res.data) : []);
	let editing = $state<Job | null>(null);
	let repoId = $state<string | null>(page.url.searchParams.get('repo'));
	const repo = $derived<Repo | undefined>(res.data?.repos.find((r) => r.id === repoId));
	let setup = $state(false);
	let notice = $state<{ text: string; ok: boolean; at: number } | null>(null);

	const actions = {
		onChanged: () => void res.refresh(),
		onNotice: (text: string, ok: boolean) => (notice = { text, ok, at: Date.now() })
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

<Notice {notice} />

{#if res.error && !res.data}
	<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<Skeleton stats />
{:else}
	{#if res.error}<div class="mb-4">
			<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
		</div>{/if}
	<BackupStats jobs={res.data.jobs} runs={res.data.runs} storage={res.data.storage} />
	{#if groups.length}
		<BackupsTable
			{slug}
			{groups}
			runs={res.data.runs}
			{canWrite}
			onEdit={(j: Job) => (editing = $state.snapshot(j))}
			onRepo={(r: Repo) => (repoId = r.id)}
			{actions}
		/>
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

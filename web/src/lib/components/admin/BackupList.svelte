<script lang="ts">
	// Hub self-backups (routes 38-39): list, "Create now", next scheduled run, and the CLI command
	// that is the only way to download an archive (O-12, S0-BAK-6).
	import Pager from '#lib/components/common/Pager.svelte';
	import Archive from '@lucide/svelte/icons/archive';
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SelfBackup, SystemInfo } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, goTime } from '#lib/utils/time.js';

	const backups = poll(
		(signal) => api.get<{ items: SelfBackup[] }>('/self-backups', { signal }),
		30_000
	);
	$effect(() => backups.start());

	// The schedule's next run comes from the job runner (S0-SET-3); optional, so failures are quiet.
	let nextRun = $state<number | null>(null);
	let lastError = $state('');
	async function loadNext() {
		try {
			const s = await api.get<SystemInfo>('/system');
			const job = s.jobs.find((j) => j.Name === 'selfbackup');
			nextRun = job ? goTime(job.NextRun) : null;
			lastError = job?.LastErr ?? '';
		} catch {
			nextRun = null;
			lastError = '';
		}
	}
	$effect(() => {
		void loadNext();
	});

	let creating = $state(false);
	async function handleCreate() {
		creating = true;
		try {
			const b = await api.post<SelfBackup>('/self-backups');
			toast.success(t('admin.backup.created', { name: b.name }), formatBytes(b.size));
			void backups.refresh();
		} catch (e) {
			toast.error(t('admin.backup.failed'), errorMessage(e, 'settings'));
		} finally {
			creating = false;
		}
	}

	const items = $derived([...(backups.data?.items ?? [])].sort((a, b) => b.created - a.created));
	const command = $derived(
		`watchet backup download ${items[0]?.name ?? '<name>'} --out ./${items[0]?.name ?? '<name>'}`
	);
</script>

<div class="mt-2 flex flex-col gap-4">
	<div class="flex items-center gap-3">
		<h3 class="text-sm font-semibold">{t('admin.backup.archives')}</h3>
		{#if nextRun}
			<span class="text-xs text-text-tertiary">
				{t('admin.backup.next', { date: formatDateTime(nextRun) })}
			</span>
		{/if}
		<Button class="ml-auto" variant="outline" loading={creating} onclick={handleCreate}>
			{t('admin.backup.create')}
		</Button>
	</div>

	{#if lastError}
		<Callout tone="danger">{t('admin.backup.last_failed', { error: lastError })}</Callout>
	{/if}

	{#if backups.loading && !backups.data}
		<Skeleton rows={3} height={36} />
	{:else if backups.error && !backups.data}
		<ErrorState error={backups.error} scope="settings" onretry={backups.refresh} />
	{:else if items.length === 0}
		<Card.Root><EmptyState icon={Archive} title={t('admin.backup.empty')} /></Card.Root>
	{:else}
		<Card.Root>
			<Pager {items}>
				{#snippet children(pageItems: typeof items)}
					<Table.Root>
						<Table.Header>
							<Table.Row>
								<Table.Head>{t('admin.backup.col_name')}</Table.Head>
								<Table.Head class="text-right">{t('admin.backup.col_size')}</Table.Head>
								<Table.Head>{t('admin.backup.col_created')}</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each pageItems as b (b.name)}
								<Table.Row>
									<Table.Cell class="font-mono text-xs">{b.name}</Table.Cell>
									<Table.Cell class="text-right">{formatBytes(b.size)}</Table.Cell>
									<Table.Cell class="text-text-tertiary">
										<TimeAgo ms={b.created} style="short" />
									</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				{/snippet}
			</Pager>
		</Card.Root>
	{/if}

	<div class="flex flex-col gap-1.5">
		<p class="text-[0.8125rem] font-medium text-text-secondary">{t('admin.backup.download')}</p>
		<CodeBlock code={command} />
		<p class="text-xs text-text-tertiary">{t('admin.backup.download_help')}</p>
	</div>
</div>

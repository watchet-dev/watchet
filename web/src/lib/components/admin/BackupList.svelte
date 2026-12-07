<script lang="ts">
	// Hub self-backups (routes 38-39): list, "Create now", next scheduled run, and the CLI command
	// that is the only way to download an archive (O-12, S0-BAK-6).
	import Archive from '@lucide/svelte/icons/archive';
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SelfBackup, SystemInfo } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from '#lib/components/settings/Button.svelte';
	import CopyBlock from '#lib/components/settings/CopyBlock.svelte';
	import Empty from '#lib/components/settings/Empty.svelte';
	import ErrorCallout from '#lib/components/settings/ErrorCallout.svelte';
	import Skeleton from '#lib/components/settings/Skeleton.svelte';
	import { errorText } from '#lib/components/settings/errors.js';
	import { bytes, dateTime, goTime, relTime } from '#lib/components/settings/format.js';
	import { card, td, th } from '#lib/components/settings/table.js';
	import { toast } from '#lib/components/settings/toast.svelte.js';

	const backups = poll(
		(signal) => api.get<{ items: SelfBackup[] }>('/self-backups', { signal }),
		30_000
	);
	$effect(() => backups.start());

	// The schedule's next run comes from the job runner (S0-SET-3); optional, so failures are quiet.
	let nextRun = $state<number | null>(null);
	async function loadNext() {
		try {
			const s = await api.get<SystemInfo>('/system');
			const job = s.jobs.find((j) => j.Name === 'selfbackup');
			nextRun = job ? goTime(job.NextRun) : null;
		} catch {
			nextRun = null;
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
			toast.success(t('admin.backup.created', { name: b.name }), bytes(b.size));
			void backups.refresh();
		} catch (e) {
			toast.error(t('admin.backup.failed'), errorText(e));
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
			<span class="text-xs text-text-tertiary" title={dateTime(nextRun)}>
				{t('admin.backup.next', { date: dateTime(nextRun) })}
			</span>
		{/if}
		<Button class="ml-auto" loading={creating} onclick={handleCreate}>
			{t('admin.backup.create')}
		</Button>
	</div>

	{#if backups.loading && !backups.data}
		<Skeleton rows={3} height="h-9" />
	{:else if backups.error && !backups.data}
		<ErrorCallout error={backups.error} onretry={backups.refresh} />
	{:else if items.length === 0}
		<div class={card}><Empty icon={Archive} title={t('admin.backup.empty')} /></div>
	{:else}
		<div class={card}>
			<table class="w-full border-collapse">
				<thead>
					<tr>
						<th class={th}>{t('admin.backup.col_name')}</th>
						<th class="{th} text-right">{t('admin.backup.col_size')}</th>
						<th class={th}>{t('admin.backup.col_created')}</th>
					</tr>
				</thead>
				<tbody>
					{#each items as b (b.name)}
						<tr class="hover:bg-fill-hover">
							<td class="{td} font-mono text-xs">{b.name}</td>
							<td class="{td} text-right">{bytes(b.size)}</td>
							<td class="{td} text-text-tertiary" title={dateTime(b.created)}>
								{relTime(b.created)}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}

	<div class="flex flex-col gap-1.5">
		<p class="text-[13px] font-medium text-text-secondary">{t('admin.backup.download')}</p>
		<CopyBlock value={command} />
		<p class="text-xs text-text-tertiary">{t('admin.backup.download_help')}</p>
	</div>
</div>

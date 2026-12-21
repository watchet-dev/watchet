<script lang="ts">
	// Admin → System (GET /system, S0-OBS-3) with About (version, commit), the health breakdown
	// (GET /health), and the hub's own incidents.
	import Pager from '#lib/components/common/Pager.svelte';
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SystemInfo } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import BackupStorageCard from '#lib/components/admin/BackupStorageCard.svelte';
	import HealthCard from '#lib/components/admin/HealthCard.svelte';
	import HubIncidents from '#lib/components/admin/HubIncidents.svelte';
	import InfoCard from '#lib/components/admin/InfoCard.svelte';
	import JobsTable from '#lib/components/admin/JobsTable.svelte';
	import NetcheckCard from '#lib/components/admin/NetcheckCard.svelte';
	import PendingTargets from '#lib/components/admin/PendingTargets.svelte';
	import TelegramBotCard from '#lib/components/admin/TelegramBotCard.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDurationShort, formatNumber } from '#lib/utils/format.js';
	import { formatDateTime } from '#lib/utils/time.js';

	const sys = poll((signal) => api.get<SystemInfo>('/system', { signal }), 30_000);
	$effect(() => sys.start());

	const num = (n: number) => formatNumber(n);
</script>

<div class="max-w-[75rem]">
	<PageHeader title={t('admin.sys.title')} subtitle={t('admin.sys.subtitle')} />

	<section class="mb-8"><HubIncidents /></section>

	{#if sys.loading && !sys.data}
		<Skeleton rows={6} height={64} />
	{:else if sys.error && !sys.data}
		<ErrorState error={sys.error} scope="settings" onretry={sys.refresh} />
	{:else if sys.data}
		{@const s = sys.data}
		{#if s.disk_low}
			<div class="mb-5"><Callout tone="warning">{t('admin.sys.disk_low')}</Callout></div>
		{/if}
		<div class="grid grid-cols-2 gap-4">
			<HealthCard />
			<InfoCard
				title={t('admin.sys.about')}
				rows={[
					{ label: t('admin.sys.version'), value: s.version, mono: true },
					{ label: t('admin.sys.commit'), value: s.commit, mono: true },
					{ label: t('admin.sys.build_date'), value: s.build_date || '—', mono: true },
					{ label: t('admin.sys.go'), value: s.go_version, mono: true },
					{ label: t('admin.sys.sqlite'), value: s.sqlite_version, mono: true }
				]}
			/>
			<InfoCard
				title={t('admin.sys.runtime')}
				rows={[
					{ label: t('admin.sys.started'), value: formatDateTime(s.started_ms) },
					{ label: t('admin.sys.uptime'), value: formatDurationShort(s.uptime_s * 1000) },
					{ label: t('admin.sys.rss'), value: formatBytes(s.rss_bytes) },
					{ label: t('admin.sys.goroutines'), value: num(s.goroutines) },
					{
						label: t('admin.sys.writer'),
						value: t('admin.sys.writer_value', {
							commits: num(s.writer.commits),
							rollbacks: num(s.writer.rollbacks),
							busy: num(s.writer.busy),
							slow: num(s.writer.slow),
							queue: s.writer.queue_normal + s.writer.queue_low
						})
					}
				]}
			/>
			<InfoCard
				title={t('admin.sys.storage')}
				rows={[
					{ label: t('admin.sys.data_dir'), value: s.data_dir, mono: true },
					{ label: t('admin.sys.data_dir_size'), value: formatBytes(s.data_dir_bytes) },
					{ label: t('admin.sys.db'), value: formatBytes(s.db_bytes) },
					{ label: t('admin.sys.wal'), value: formatBytes(s.wal_bytes) },
					{ label: t('admin.sys.disk_free'), value: formatBytes(s.disk_free_bytes) }
				]}
			>
				{#snippet badge()}
					{#if s.disk_low}
						<StatusBadge tone="warning">{t('admin.sys.low')}</StatusBadge>
					{:else}
						<StatusBadge tone="success">{t('admin.sys.ok')}</StatusBadge>
					{/if}
				{/snippet}
			</InfoCard>
			<InfoCard
				title={t('admin.sys.keys')}
				rows={[
					{ label: t('admin.sys.active_key'), value: s.keyring.active_kid || '—', mono: true },
					{ label: t('admin.sys.all_keys'), value: s.keyring.kids.join(', ') || '—', mono: true },
					{
						label: t('admin.sys.url_locks'),
						value:
							[
								s.url_locks.public_url ? t('admin.set.f.public_url') : '',
								s.url_locks.machine_url ? t('admin.set.f.machine_url') : ''
							]
								.filter(Boolean)
								.join(', ') || t('admin.sys.none')
					}
				]}
			/>
			<NetcheckCard />
			<BackupStorageCard />
			<PendingTargets />
			<TelegramBotCard />
		</div>

		<h2 class="mt-8 mb-3 text-base font-semibold tracking-[-0.01em]">{t('admin.sys.jobs')}</h2>
		<JobsTable jobs={s.jobs} />

		<h2 class="mt-8 mb-3 text-base font-semibold tracking-[-0.01em]">{t('admin.sys.config')}</h2>
		<Card.Root>
			<Pager items={s.config}>
				{#snippet children(pageItems: SystemInfo['config'])}
					<Table.Root>
						<Table.Header>
							<Table.Row>
								<Table.Head>{t('admin.sys.key')}</Table.Head>
								<Table.Head>{t('admin.sys.value')}</Table.Head>
								<Table.Head>{t('admin.sys.source')}</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each pageItems as c (c.key)}
								<Table.Row>
									<Table.Cell class="font-mono text-xs">{c.key}</Table.Cell>
									<Table.Cell class="max-w-[30rem] truncate font-mono text-xs" title={c.value}>
										{c.value || '—'}
									</Table.Cell>
									<Table.Cell class="text-text-tertiary">{c.source}</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				{/snippet}
			</Pager>
		</Card.Root>
	{/if}
</div>

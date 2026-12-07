<script lang="ts">
	// Admin → System (GET /system, S0-OBS-3) with About (version, commit).
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SystemInfo } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import InfoCard from '#lib/components/admin/InfoCard.svelte';
	import JobsTable from '#lib/components/admin/JobsTable.svelte';
	import Badge from '#lib/components/settings/Badge.svelte';
	import Callout from '#lib/components/settings/Callout.svelte';
	import ErrorCallout from '#lib/components/settings/ErrorCallout.svelte';
	import PageHeader from '#lib/components/settings/PageHeader.svelte';
	import Skeleton from '#lib/components/settings/Skeleton.svelte';
	import { bytes, dateTime, duration } from '#lib/components/settings/format.js';
	import { card, td, th } from '#lib/components/settings/table.js';

	const sys = poll((signal) => api.get<SystemInfo>('/system', { signal }), 30_000);
	$effect(() => sys.start());

	const num = (n: number) => n.toLocaleString();
</script>

<div class="max-w-[1200px]">
	<PageHeader title={t('admin.sys.title')} description={t('admin.sys.subtitle')} />

	{#if sys.loading && !sys.data}
		<Skeleton rows={6} height="h-16" />
	{:else if sys.error && !sys.data}
		<ErrorCallout error={sys.error} onretry={sys.refresh} />
	{:else if sys.data}
		{@const s = sys.data}
		{#if s.disk_low}
			<div class="mb-5"><Callout tone="warning">{t('admin.sys.disk_low')}</Callout></div>
		{/if}
		<div class="grid grid-cols-2 gap-4">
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
					{ label: t('admin.sys.started'), value: dateTime(s.started_ms) },
					{ label: t('admin.sys.uptime'), value: duration(s.uptime_s) },
					{ label: t('admin.sys.rss'), value: bytes(s.rss_bytes) },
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
					{ label: t('admin.sys.data_dir_size'), value: bytes(s.data_dir_bytes) },
					{ label: t('admin.sys.db'), value: bytes(s.db_bytes) },
					{ label: t('admin.sys.wal'), value: bytes(s.wal_bytes) },
					{ label: t('admin.sys.disk_free'), value: bytes(s.disk_free_bytes) }
				]}
			>
				{#snippet badge()}
					{#if s.disk_low}
						<Badge tone="warning" dot>{t('admin.sys.low')}</Badge>
					{:else}
						<Badge tone="success" dot>{t('admin.sys.ok')}</Badge>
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
		</div>

		<h2 class="mt-8 mb-3 text-base font-semibold tracking-[-0.01em]">{t('admin.sys.jobs')}</h2>
		<JobsTable jobs={s.jobs} />

		<h2 class="mt-8 mb-3 text-base font-semibold tracking-[-0.01em]">{t('admin.sys.config')}</h2>
		<div class={card}>
			<table class="w-full border-collapse">
				<thead>
					<tr>
						<th class={th}>{t('admin.sys.key')}</th>
						<th class={th}>{t('admin.sys.value')}</th>
						<th class={th}>{t('admin.sys.source')}</th>
					</tr>
				</thead>
				<tbody>
					{#each s.config as c (c.key)}
						<tr class="hover:bg-fill-hover">
							<td class="{td} font-mono text-xs">{c.key}</td>
							<td class="{td} max-w-[480px] truncate font-mono text-xs" title={c.value}>
								{c.value || '—'}
							</td>
							<td class="{td} text-text-tertiary">{c.source}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</div>

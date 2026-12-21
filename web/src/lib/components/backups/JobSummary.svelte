<script lang="ts">
	import { untrack } from 'svelte';
	import { all, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Job, Source } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ago, duration, jobTone, scheduleLabel } from './format.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import RetentionPending from './RetentionPending.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import { card } from '#lib/components/common/styles.js';

	type Props = { slug: string; job: Job; canWrite: boolean; onChanged: () => void };
	let { slug, job, canWrite, onChanged }: Props = $props();

	// The dump tool version and the agent's last report come only with the source list, read once
	// for the job's server.
	const sources = poll(() =>
		all<Source>(ws(slug, '/backups/sources'), { server: untrack(() => job.server_id) })
	);
	$effect(() => sources.start());
	const source = $derived(sources.data?.find((s) => s.id === job.source.id));

	const r = $derived(job.retention);
	const status = $derived(
		job.active_run_id
			? t('backups.running')
			: job.missed_since_ms != null
				? t('backups.missed_since', { time: formatDateTime(job.missed_since_ms) })
				: job.last_status && job.last_status !== 'never'
					? `${t(`backups.run.${job.last_status}`)} · ${ago(job.last_run_ms)}`
					: t('backups.never')
	);
</script>

{#snippet fact(name: string, value: string, sub = '', tone = '')}
	<div>
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class="mt-0.5 text-sm text-text-primary tabular-nums {tone}">{value}</dd>
		{#if sub}<dd class="text-xs text-text-tertiary">{sub}</dd>{/if}
	</div>
{/snippet}

<div class="{card} mb-6 p-5">
	{#if !job.source.present}
		<Callout tone="warning" class="mb-4">{t('backups.source.removed_text')}</Callout>
	{/if}
	{#if job.source.error}
		<p class="mb-4 text-sm text-danger">{job.source.error}</p>
	{/if}
	<dl class="grid grid-cols-4 gap-x-6 gap-y-4">
		{@render fact(
			t('backups.edit.schedule'),
			scheduleLabel(job.schedule),
			`${job.schedule} · ${job.time_zone}`
		)}
		{@render fact(
			t('backups.col.next'),
			job.enabled
				? job.next_run_ms != null
					? formatDateTime(job.next_run_ms)
					: '—'
				: t('backups.disabled')
		)}
		{@render fact(t('backups.status'), status, '', tones[jobTone(job)].text)}
		{@render fact(
			t('backups.last_success'),
			job.last_success_ms != null ? formatDateTime(job.last_success_ms) : t('backups.never'),
			job.last_size_bytes != null ? formatBytes(job.last_size_bytes) : ''
		)}
		{@render fact(
			t('backups.edit.retention'),
			t('backups.retention_value', {
				last: r.last,
				daily: r.daily,
				weekly: r.weekly,
				monthly: r.monthly
			})
		)}
		{@render fact(t('backups.edit.timeout'), duration(job.timeout_s * 1000))}
		{@render fact(t('backups.col.snapshots'), String(job.snapshot_count))}
		{@render fact(
			t('backups.database'),
			job.source.database || '—',
			job.source.docker
				? t('backups.source.in_container', {
						type: t(`backups.type.${job.source.type}`),
						container: job.source.docker
					})
				: t(`backups.type.${job.source.type}`)
		)}
		{@render fact(
			t('backups.source.tool'),
			source?.tool_version || '—',
			source ? t('backups.source.reported', { time: ago(source.updated) }) : ''
		)}
	</dl>
	{#if job.retention_pending && job.retention_effective_ms != null}
		<RetentionPending {slug} {job} {canWrite} {onChanged} />
	{/if}
</div>

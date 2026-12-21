<script lang="ts">
	import type { Repo } from '#lib/api/types/backups.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { MAINTENANCE_CRON, ago, scheduleLabel, windowPhase } from './format.js';
	import { budgetPct } from './summary.js';
	import { repoPlace } from './targets.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';

	type Props = { repo: Repo; limitBytes: number };
	let { repo, limitBytes }: Props = $props();

	const pct = $derived(Math.round(budgetPct(repo.used_bytes, repo.trash_bytes, limitBytes)));
	const result = (ok: boolean | null) =>
		ok == null ? '' : ok ? t('backups.repo.ok') : t('backups.repo.failed');
	const win = $derived(windowPhase(repo.window));
	const winText = $derived(
		win.at == null
			? t('backups.repo.window_none')
			: t(`backups.repo.window_${win.phase}`, { time: formatDateTime(win.at) })
	);
	const winNote = $derived(
		repo.window?.allowed
			? t('backups.repo.window_allowed')
			: repo.window?.held
				? t('backups.repo.held')
				: ''
	);
</script>

{#snippet fact(name: string, value: string, tone = '', sub = '')}
	<div>
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class="mt-0.5 text-sm text-text-primary tabular-nums {tone}">{value}</dd>
		{#if sub}<dd class="text-xs text-text-tertiary">{sub}</dd>{/if}
	</div>
{/snippet}

<dl class="grid grid-cols-3 gap-x-4 gap-y-3">
	{@render fact(t('backups.repo.size'), formatBytes(repo.used_bytes))}
	{@render fact(t('backups.repo.trash'), formatBytes(repo.trash_bytes))}
	{@render fact(
		t('backups.repo.budget'),
		t('backups.repo.budget_value', { pct, limit: formatBytes(limitBytes) })
	)}
	{@render fact(
		t('backups.repo.maintenance'),
		repo.maintenance_active
			? t('backups.repo.maintenance_running')
			: `${ago(repo.last_maintenance_ms)} ${result(repo.last_maintenance_ok)}`,
		repo.last_maintenance_ok === false ? 'text-warning' : '',
		t('backups.repo.maintenance_slot', { slot: scheduleLabel(MAINTENANCE_CRON) })
	)}
	{@render fact(
		t('backups.repo.check'),
		`${ago(repo.last_check_ms)} ${result(repo.last_check_ok)}`,
		repo.last_check_ok === false ? 'text-danger' : ''
	)}
	{@render fact(
		t('backups.repo.window'),
		winText,
		repo.window?.held ? 'text-warning' : '',
		winNote
	)}
	{@render fact(
		t('backups.repo.initialized'),
		repo.initialized_ms != null ? formatDateTime(repo.initialized_ms) : '—'
	)}
	{@render fact(
		t('backups.repo.password'),
		repo.password_confirmed_ms != null
			? formatDateTime(repo.password_confirmed_ms)
			: t('backups.repo.password_short'),
		repo.password_confirmed_ms == null ? 'text-warning' : ''
	)}
	{@render fact(t('backups.repo.restic'), repo.restic_version || '—')}
	<div class="col-span-3">
		<dt class="text-xs text-text-tertiary">{t('backups.repo.place')}</dt>
		<dd class="mt-0.5 flex flex-wrap items-center gap-2 text-sm text-text-primary">
			{t(`backups.repo.place.${repoPlace(repo)}`)}
			{#if repo.frozen}<StatusBadge tone="neutral">{t('backups.repo.frozen')}</StatusBadge>{/if}
			{#if repo.moving}<StatusBadge tone="info">{t('backups.repo.moving')}</StatusBadge>{/if}
		</dd>
		{#if repo.location}
			<dd class="mt-0.5 truncate font-mono text-xs text-text-tertiary" title={repo.location}>
				{repo.location}
			</dd>
		{/if}
	</div>
	<div class="col-span-3">
		<dt class="text-xs text-text-tertiary">{t('backups.repo.url')}</dt>
		{#if repo.repo_url}
			<dd class="mt-0.5 flex items-center gap-1 font-mono text-xs text-text-primary">
				<span class="min-w-0 truncate" title={repo.repo_url}>{repo.repo_url}</span>
				<CopyButton text={repo.repo_url} class="shrink-0" />
			</dd>
		{:else}
			<dd class="mt-0.5 text-sm text-text-tertiary">{t('backups.repo.url_unset')}</dd>
		{/if}
	</div>
</dl>
{#if repo.unknown_snapshots > 0}
	<p class="mt-3 text-[0.8125rem] text-warning">
		{tn('backups.repo.unknown', repo.unknown_snapshots)}
	</p>
{/if}
{#if repo.frozen}
	<p class="mt-3 text-[0.8125rem] text-text-secondary">{t('backups.repo.frozen_text')}</p>
{:else if repo.archived_ms != null}
	<p class="mt-3 text-[0.8125rem] text-text-secondary">
		{t('backups.repo.archived_at', { time: formatDateTime(repo.archived_ms) })}
		{#if repo.archived_reason}({repo.archived_reason}){/if}
	</p>
{/if}

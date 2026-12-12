<script lang="ts">
	import type { Repo } from '#lib/api/types/backups.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { ago } from './format.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';

	type Props = { repo: Repo; limitBytes: number };
	let { repo, limitBytes }: Props = $props();

	const pct = $derived(limitBytes > 0 ? Math.round((repo.used_bytes / limitBytes) * 100) : 0);
	const result = (ok: boolean | null) =>
		ok == null ? '' : ok ? t('backups.repo.ok') : t('backups.repo.failed');
</script>

{#snippet fact(name: string, value: string, tone = '')}
	<div>
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class="mt-0.5 text-sm text-text-primary tabular-nums {tone}">{value}</dd>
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
		repo.last_maintenance_ok === false ? 'text-warning' : ''
	)}
	{@render fact(
		t('backups.repo.check'),
		`${ago(repo.last_check_ms)} ${result(repo.last_check_ok)}`,
		repo.last_check_ok === false ? 'text-danger' : ''
	)}
	{@render fact(t('backups.repo.restic'), repo.restic_version || '—')}
</dl>
{#if repo.unknown_snapshots > 0}
	<p class="mt-3 text-[0.8125rem] text-warning">
		{tn('backups.repo.unknown', repo.unknown_snapshots)}
	</p>
{/if}
{#if repo.archived_ms != null}
	<p class="mt-3 text-[0.8125rem] text-text-secondary">
		{t('backups.repo.archived_at', { time: formatDateTime(repo.archived_ms) })}
		{#if repo.archived_reason}({repo.archived_reason}){/if}
	</p>
{/if}

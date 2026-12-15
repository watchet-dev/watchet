<script lang="ts">
	import type { Job, Run, Storage } from '#lib/api/types/backups.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { jobName, when } from './format.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import Tip from '#lib/components/common/Tip.svelte';
	import { budgetPct, summarize } from './summary.js';

	type Props = { jobs: Job[]; runs: Record<string, Run[]>; storage: Storage };
	let { jobs, runs, storage }: Props = $props();

	const s = $derived(summarize(jobs, runs));
	const first = $derived(s.problems[0]);
	const pct = $derived(budgetPct(storage.used_bytes, storage.trash_bytes, storage.limit_bytes));
	const at = (j: Job) => t('backups.on_server', { name: jobName(j), server: j.server_name });
</script>

{#snippet perRepo()}
	<ul class="space-y-0.5 tabular-nums">
		{#each storage.repos as r (r.repo_id)}
			<li>
				{r.server_name}{#if r.archived}
					({t('backups.repo.archived')}){/if}:
				{t('backups.stat.repo_line', {
					used: formatBytes(r.used_bytes),
					trash: formatBytes(r.trash_bytes)
				})}
			</li>
		{/each}
	</ul>
{/snippet}

<div class="mb-6 grid grid-cols-4 gap-4">
	<StatCard label={t('backups.stat.on_schedule')}>
		{#snippet value()}
			<span class={s.problems.length ? 'text-text-primary' : 'text-success'}>{s.onSchedule}</span>
			<small class="text-sm font-normal text-text-tertiary">
				{t('backups.of', { n: s.enabled })}
			</small>
		{/snippet}
		{#snippet note()}
			{#if first}
				<span class="text-danger">
					{first.missed_since_ms != null
						? t('backups.stat.missed', { name: jobName(first) })
						: t('backups.stat.failed', { name: jobName(first) })}
					{#if s.problems.length > 1}{tn('backups.stat.more', s.problems.length - 1)}{/if}
				</span>
			{:else if s.recentTotal}
				{t('backups.stat.recent', { good: s.recentGood, total: s.recentTotal })}
			{:else}
				{t('backups.stat.no_runs')}
			{/if}
		{/snippet}
	</StatCard>
	<StatCard label={t('backups.stat.last_run')}>
		{#snippet value()}{when(s.lastRun?.last_run_ms)}{/snippet}
		{#snippet note()}{s.lastRun ? at(s.lastRun) : t('backups.never')}{/snippet}
	</StatCard>
	<StatCard label={t('backups.stat.next_run')}>
		{#snippet value()}{when(s.nextRun?.next_run_ms)}{/snippet}
		{#snippet note()}{s.nextRun ? at(s.nextRun) : t('backups.stat.nothing_scheduled')}{/snippet}
	</StatCard>
	<StatCard label={t('backups.stat.stored')}>
		{#snippet value()}
			{#if storage.repos.length}
				<Tip
					content={perRepo}
					class="cursor-help underline decoration-text-muted decoration-dotted underline-offset-4"
				>
					{formatBytes(storage.used_bytes)}
				</Tip>
			{:else}{formatBytes(storage.used_bytes)}{/if}
		{/snippet}
		{#snippet note()}
			<div class="flex items-center justify-between gap-2">
				<span>
					{t('backups.stat.trash', { trash: formatBytes(storage.trash_bytes) })} ·
					{t('backups.stat.of_limit', { limit: formatBytes(storage.limit_bytes) })}
				</span>
				<span class="tabular-nums">{Math.round(pct)}%</span>
			</div>
			<div class="mt-1.5 h-1 rounded-full bg-track">
				<div
					class="h-1 rounded-full {pct >= 95
						? 'bg-danger'
						: pct >= 80
							? 'bg-warning'
							: 'bg-chart-1'}"
					style="width: {pct}%"
				></div>
			</div>
		{/snippet}
	</StatCard>
</div>

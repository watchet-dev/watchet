<script lang="ts">
	// Scheduled jobs of the hub (S0-OBS-3 `jobs`): schedule, state, next run, last success, failures.
	import type { JobStatus } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/settings/Badge.svelte';
	import { dateTime, goTime, relTime } from '#lib/components/settings/format.js';
	import { card, td, th } from '#lib/components/settings/table.js';

	type Props = { jobs: JobStatus[] };
	let { jobs }: Props = $props();

	const sorted = $derived([...jobs].sort((a, b) => a.Name.localeCompare(b.Name)));
	const when = (s: string) => {
		const ms = goTime(s);
		return ms ? { text: relTime(ms), title: dateTime(ms) } : { text: '—', title: '' };
	};
	const next = (s: string) => {
		const ms = goTime(s);
		return ms ? dateTime(ms) : '—';
	};
</script>

<div class="{card} overflow-x-auto">
	<table class="w-full border-collapse">
		<thead>
			<tr>
				<th class={th}>{t('admin.sys.job')}</th>
				<th class={th}>{t('admin.sys.schedule')}</th>
				<th class={th}>{t('admin.sys.state')}</th>
				<th class={th}>{t('admin.sys.next_run')}</th>
				<th class={th}>{t('admin.sys.last_success')}</th>
				<th class="{th} text-right">{t('admin.sys.runs')}</th>
				<th class="{th} text-right">{t('admin.sys.failures')}</th>
			</tr>
		</thead>
		<tbody>
			{#each sorted as j (j.Name)}
				{@const last = when(j.LastSuccess)}
				<tr class="hover:bg-fill-hover">
					<td class="{td} font-mono text-xs">{j.Name}</td>
					<td class="{td} font-mono text-xs text-text-tertiary">{j.Schedule || '—'}</td>
					<td class={td}>
						{#if j.Running}
							<Badge tone="info" dot>{t('admin.sys.running')}</Badge>
						{:else if j.LastErr}
							<span title={j.LastErr}>
								<Badge tone="danger" dot>{t('admin.sys.failed')}</Badge>
							</span>
						{:else}
							<Badge tone="success" dot>{t('admin.sys.ok')}</Badge>
						{/if}
					</td>
					<td class="{td} text-text-tertiary">{next(j.NextRun)}</td>
					<td class="{td} text-text-tertiary" title={last.title}>{last.text}</td>
					<td class="{td} text-right">{j.Runs}</td>
					<td class="{td} text-right {j.Failures > 0 ? 'text-danger' : ''}">{j.Failures}</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

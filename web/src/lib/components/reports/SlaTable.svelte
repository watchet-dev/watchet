<script lang="ts">
	// A report: the overall figures, then a row per site, the worst uptime first (S21-REP-1).
	import type { SlaReport } from '#lib/api/types/reports.js';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDurationShort, formatNumber, formatUptime } from '#lib/utils/format.js';

	type Props = { report: SlaReport };
	let { report }: Props = $props();
	const percent = (v: number | null) => (v == null ? '—' : formatUptime(v / 100, 3));
	const seconds = (v: number) => (v ? formatDurationShort(v * 1000) : '—');
	const rows = $derived(
		[...report.sites].sort(
			(a, b) => (a.uptime ?? 101) - (b.uptime ?? 101) || a.name.localeCompare(b.name)
		)
	);
	const sum = (of: (s: SlaReport['sites'][number]) => number) =>
		report.sites.reduce((n, s) => n + of(s), 0);
</script>

<div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
	<StatCard label={t('reports.uptime')} value={percent(report.uptime)} />
	<StatCard label={t('reports.sites')} value={formatNumber(report.sites.length)} />
	<StatCard label={t('reports.outages')} value={formatNumber(sum((s) => s.outages))} />
	<StatCard label={t('reports.down')} value={seconds(sum((s) => s.down_s))} />
</div>
<Card.Root class="gap-0 py-0">
	<Table.Root class="min-w-[52rem] table-fixed tabular-nums">
		<Table.Header>
			<Table.Row>
				<Table.Head>{t('reports.col.site')}</Table.Head>
				<Table.Head class="w-28 text-right">{t('reports.uptime')}</Table.Head>
				<Table.Head class="w-28 text-right">{t('reports.down')}</Table.Head>
				<Table.Head class="w-24 text-right">{t('reports.outages')}</Table.Head>
				<Table.Head class="w-32 text-right">{t('reports.maintenance')}</Table.Head>
				<Table.Head class="w-28 text-right">{t('reports.no_data')}</Table.Head>
				<Table.Head class="w-32 text-right">{t('reports.avg')}</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each rows as s (s.id)}
				<Table.Row>
					<Table.Cell class="truncate font-semibold" title={s.name}>{s.name}</Table.Cell>
					<Table.Cell class="text-right">{percent(s.uptime)}</Table.Cell>
					<Table.Cell class="text-right">{seconds(s.down_s)}</Table.Cell>
					<Table.Cell class="text-right">{formatNumber(s.outages)}</Table.Cell>
					<Table.Cell class="text-right">{seconds(s.maintenance_s)}</Table.Cell>
					<Table.Cell class="text-right">{seconds(s.no_data_s)}</Table.Cell>
					<Table.Cell class="text-right">
						{s.avg_ms == null ? '—' : t('reports.ms', { n: formatNumber(s.avg_ms) })}
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</Card.Root>

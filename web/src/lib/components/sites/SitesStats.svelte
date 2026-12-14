<script lang="ts">
	// Four stat tiles above the sites table (mockup L "Sites").
	import StatCard from '#lib/components/common/StatCard.svelte';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { formatNumber } from '#lib/utils/format.js';
	import type { SitesSummary } from './chart.js';
	import { pct } from './format.js';
	import type { TrendRange } from './periods.js';

	/** `trend`: the sparklines' period, which the average response covers. */
	type Props = { sum: SitesSummary; certs: number | null; warnDays: number; trend: TrendRange };
	let { sum, certs, warnDays, trend }: Props = $props();
</script>

<div class="grid grid-cols-4 gap-4">
	<StatCard
		label={t('sites.stat.up_now')}
		value={sum.up}
		unit={t('sites.stat.of', { n: sum.active })}
		tone={sum.down === 0 && sum.up > 0 ? 'ok' : undefined}
	>
		<div class="mt-1.5 text-xs leading-5.5 text-text-muted">
			{#if sum.down}<span class="text-danger">{tn('sites.stat.down', sum.down)}</span>
			{:else if sum.degraded}<span class="text-warning">
					{tn('sites.stat.degraded', sum.degraded)}
				</span>
			{:else if sum.paused}{tn('sites.stat.paused', sum.paused)}
			{:else}{t('sites.stat.all_up')}{/if}
		</div>
	</StatCard>
	<StatCard
		label={t('sites.stat.uptime')}
		value={pct(sum.uptime24)}
		unit={sum.uptime24 != null ? '%' : undefined}
		note={t('sites.stat.all_together')}
	/>
	<StatCard
		label={t('sites.stat.avg_response')}
		value={sum.avgMs == null ? '—' : formatNumber(sum.avgMs)}
		unit={sum.avgMs != null ? 'ms' : undefined}
		note={t(trend === '24h' ? 'sites.stat.last_24h' : 'sites.stat.last_7d')}
	/>
	<StatCard
		label={t('sites.stat.certificates')}
		value={certs ?? '—'}
		unit={t('sites.stat.need_attention')}
		tone={certs ? 'warning' : undefined}
		note={t('sites.stat.within', { n: warnDays })}
	/>
</div>

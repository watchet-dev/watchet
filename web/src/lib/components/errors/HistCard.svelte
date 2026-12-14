<script lang="ts">
	// The issue's event histogram with its period (24 h, 7 or 30 days) and the total over it.
	import type { Histogram } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { card } from '#lib/components/common/styles.js';
	import { formatNumber } from '#lib/utils/format.js';
	import Bars from './Bars.svelte';
	import { HIST_PERIODS, type HistPeriod } from './hist.js';

	type Props = { hist: Histogram | null; period: HistPeriod; onperiod: (p: HistPeriod) => void };
	let { hist, period, onperiod }: Props = $props();

	const total = $derived(hist?.n.reduce((a, b) => a + b, 0) ?? 0);
	const label = $derived(
		t('errors.hist.label', { period: t(`errors.hist.period_long.${period}`) })
	);
</script>

<section class="{card} p-5">
	<div class="mb-3 flex items-center gap-3">
		<h2 class="font-semibold">{t('errors.hist.title')}</h2>
		{#if hist}<span class="text-lg font-medium tabular-nums">{formatNumber(total)}</span>{/if}
		<Segmented
			class="ml-auto"
			items={HIST_PERIODS.map((p) => ({ id: p.key, label: t(`errors.hist.period.${p.key}`) }))}
			bind:value={
				() => period,
				(v: string) => {
					const p = HIST_PERIODS.find((x) => x.key === v);
					if (p) onperiod(p.key);
				}
			}
			label={t('errors.hist.period')}
		/>
	</div>
	{#if hist}
		<Bars {hist} {label} />
	{:else}
		<div class="h-40 animate-pulse rounded-md bg-track"></div>
	{/if}
</section>

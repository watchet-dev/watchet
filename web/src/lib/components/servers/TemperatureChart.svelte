<script lang="ts">
	// Temperature chart: one line per sensor, the CPU with its max band. Nothing is drawn for a server without
	// sensors. History has no raw tier (S3-API-11), so the last hour is in minutes.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { LatestTemp, TempSeries } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { num } from './format.js';
	import { bounds, diskRes, type View } from './range.js';
	import {
		historySince,
		hottest,
		sensorLines,
		tempThresholds,
		VISIBLE_SENSORS
	} from './temperature.js';

	type Props = {
		slug: string;
		id: string;
		view: View;
		temps: LatestTemp[];
		/** The first time on the other charts of the page. */
		since: number | undefined;
		limits: { cpu: number | null; disk: number | null };
	};
	let { slug, id, view, temps, since, limits }: Props = $props();

	const path = $derived(ws(slug, `/servers/${id}/metrics/temperatures`));
	const history = poll((signal) => {
		const query = { ...bounds(view, Date.now()), res: diskRes(view.res) };
		return api.get<TempSeries>(path, { query, signal });
	}, 30_000);
	$effect(() => history.start());

	const shown = $derived(history.data && historySince(history.data, since));
	const lines = $derived(sensorLines(shown?.sensors ?? {}));
	const now = $derived(hottest(temps, 'cpu') ?? hottest(temps));
	const yMax = $derived(Math.max(100, ...lines.flatMap((l) => l.max.map((v) => v ?? 0))));
	const fmt = (v: number) => `${num(v)}°`;
	const thresholds = $derived(
		tempThresholds(lines, limits).map((x) => ({
			value: x.value,
			label: t(`servers.chart.alert_${x.kinds.join('_')}`, { v: `${num(x.value)} °C` }),
			left: x.kinds[0] === 'disk'
		}))
	);
	const series = $derived([
		...lines.map((l, i) => ({
			label: l.name,
			values: l.avg,
			color: CHART[i % CHART.length],
			dashed: i >= CHART.length
		})),
		...(lines[0]?.kind === 'cpu'
			? [{ label: t('servers.chart.max'), values: lines[0].max, color: CHART[0], bandOf: 0 }]
			: [])
	]);
</script>

{#if history.error && !history.data}
	<ErrorState error={history.error} onretry={history.refresh} />
{:else if lines.length || temps.length}
	<ChartPanel
		title={t('servers.metric.temperature')}
		info={t('servers.metric.temperature_info')}
		value={now == null ? '' : num(now)}
		unit="°C"
	>
		{#if shown}
			<!-- The chart keeps its hidden lines by position, so it starts anew when a sensor comes or goes. -->
			{#key lines.length}
				<TimeChart
					ts={shown.ts_ms}
					{series}
					{fmt}
					{yMax}
					threshold={thresholds}
					visible={VISIBLE_SENSORS}
				/>
			{/key}
		{:else}
			<Skeleton class="h-[12.5rem]" />
		{/if}
	</ChartPanel>
{/if}

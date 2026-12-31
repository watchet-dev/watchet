<script lang="ts">
	// Fan speed chart: one line per fan. Nothing is drawn for a server without fans. History has no raw tier
	// (S25-FAN-4), so the last hour is in minutes.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { FanSeries, LatestFan } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { fanLines, visibleFans } from './fans.js';
	import { num } from './format.js';
	import { bounds, diskRes, type View } from './range.js';
	import { cutBefore } from './temperature.js';

	type Props = {
		slug: string;
		id: string;
		view: View;
		fans: LatestFan[];
		/** The first time on the other charts of the page. */
		since: number | undefined;
	};
	let { slug, id, view, fans, since }: Props = $props();

	const path = $derived(ws(slug, `/servers/${id}/metrics/fans`));
	const history = poll((signal) => {
		const query = { ...bounds(view, Date.now()), res: diskRes(view.res) };
		return api.get<FanSeries>(path, { query, signal });
	}, 30_000);
	$effect(() => history.start());

	const start = $derived(history.data ? cutBefore(history.data, since) : 0);
	const lines = $derived(fanLines(history.data?.fans ?? {}));
	const fastest = $derived(Math.max(-1, ...fans.map((f) => f.rpm ?? -1)));
	const fmt = (v: number) => num(v);
	const series = $derived(
		lines.map((l, i) => ({
			label: l.name,
			values: l.avg.slice(start),
			color: CHART[i % CHART.length],
			dashed: i >= CHART.length
		}))
	);
</script>

{#if history.error && !history.data}
	<ErrorState error={history.error} onretry={history.refresh} />
{:else if lines.length || fans.length}
	<ChartPanel
		title={t('servers.metric.fans')}
		info={t('servers.metric.fans_info')}
		value={fastest < 0 ? '' : num(fastest)}
		unit={t('servers.metric.fans_unit')}
	>
		{#if history.data}
			<!-- The chart keeps its hidden lines by position, so it starts anew when a fan comes, goes or starts to turn. -->
			{#key lines.map((l) => l.name).join('\n')}
				<TimeChart
					ts={history.data.ts_ms.slice(start)}
					{series}
					{fmt}
					visible={visibleFans(lines)}
				/>
			{/key}
		{:else}
			<Skeleton class="h-[12.5rem]" />
		{/if}
	</ChartPanel>
{/if}

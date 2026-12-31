<script lang="ts">
	// CPU and memory of one container over the chosen range. History has no raw tier (S25-CH-4), so the last hour is
	// in minutes.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Container, ContainerSeries } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { cpuDigits, fromFirstValue } from './containerHistory.js';
	import { bytes, num } from './format.js';
	import { bounds, diskRes, type View } from './range.js';

	type Props = { slug: string; id: string; container: Container; view: View; recording: boolean };
	let { slug, id, container, view, recording }: Props = $props();

	const path = $derived(ws(slug, `/servers/${id}/metrics/containers`));
	// Its own value: `container` is new with every sample, and would start the polling anew.
	const name = $derived(container.name);
	const history = poll((signal) => {
		const query = { ...bounds(view, Date.now()), res: diskRes(view.res), name };
		return api.get<ContainerSeries>(path, { query, signal });
	}, 30_000);
	$effect(() => history.start());

	const shown = $derived(history.data && fromFirstValue(history.data));
	/** The first values are on their way: not for a stopped container or a range in the past. */
	const waiting = $derived(recording && container.state === 'running' && view.range !== 'custom');
	const digits = $derived(cpuDigits(shown?.cpu_max ?? []));
	const cpu = (v: number) => `${num(v, digits)}%`;
	const lines = (avg: (number | null)[], max: (number | null)[]) => [
		{ label: t('servers.chart.avg'), values: avg, color: CHART[0] },
		{ label: t('servers.chart.max'), values: max, color: CHART[0], bandOf: 0 }
	];
</script>

{#if history.error && !history.data}
	<ErrorState error={history.error} onretry={history.refresh} />
{:else if !history.data}
	<Skeleton class="h-[17.5rem] rounded-xl" />
	<Skeleton class="h-[17.5rem] rounded-xl" />
{:else if shown}
	<ChartPanel
		title={t('servers.metric.cpu')}
		info={t('servers.containers.cpu_info')}
		value={container.cpu == null ? '' : num(container.cpu, 1)}
		unit="%"
	>
		<TimeChart ts={shown.ts_ms} fmt={cpu} series={lines(shown.cpu, shown.cpu_max)} />
	</ChartPanel>
	<ChartPanel
		title={t('servers.metric.memory')}
		value={container.mem_used == null ? '' : bytes(container.mem_used)}
	>
		<TimeChart ts={shown.ts_ms} fmt={bytes} series={lines(shown.mem, shown.mem_max)} />
	</ChartPanel>
{:else}
	<EmptyState
		title={t('servers.chart.no_data')}
		text={waiting ? t('servers.containers.history_wait') : undefined}
	/>
{/if}

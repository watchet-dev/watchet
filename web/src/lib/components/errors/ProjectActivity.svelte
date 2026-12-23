<script lang="ts">
	// A project's activity in its row of the "By project" list: the 24 h sparkline on the project's own
	// scale from zero, the number of events in those hours and the time of the last one (S4-API-17).
	import type { Histogram } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import Sparkline from '#lib/components/common/Sparkline.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { formatNumber } from '#lib/utils/format.js';

	type Props = { last: number | null; spark?: Histogram; failed: boolean };
	let { last, spark, failed }: Props = $props();

	const total = $derived(spark?.n.reduce((a, b) => a + b, 0) ?? 0);
</script>

<!-- Fixed widths line the sparklines of all rows up; below lg the block is a line of its own. -->
<div
	class="order-last flex w-full items-center gap-3 text-xs whitespace-nowrap text-text-muted lg:order-none lg:w-auto"
>
	{#if last === null}
		<span class="lg:ml-35 lg:w-48">{t('errors.project.no_events')}</span>
	{:else}
		{#if spark}
			<Sparkline values={spark.n} width={128} height={28} max={Math.max(...spark.n)} />
		{:else if failed}
			<span class="w-32">{t('errors.project.spark_failed')}</span>
		{:else}
			<span class="h-7 w-32 animate-pulse rounded-xs bg-track"></span>
		{/if}
		<span class="lg:w-48">
			{#if spark}
				<span class="block text-text-secondary tabular-nums">
					{tn('errors.project.last24', total, { n: formatNumber(total) })}
				</span>
			{/if}
			<span class="block">
				{t('errors.project.last_event')}
				<TimeAgo ms={last} style="short" />
			</span>
		</span>
	{/if}
</div>

<script lang="ts">
	// One object of the page as a visitor sees it (S21-BLK-3, S21-BLK-4).
	import type { LoadMetric, PublicBlock } from '#lib/api/types/status.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import DayBars from './DayBars.svelte';
	import { METRICS } from './form.js';
	import LoadChart from './LoadChart.svelte';
	import { barsOf, blockState, stateTone, uptimeText } from './public.js';

	type Props = { block: PublicBlock; now: number; zone: string };
	let { block: b, now, zone }: Props = $props();
	const state = $derived(blockState(b));
	const bars = $derived(barsOf(b));
	const load = $derived(METRICS.filter((m: LoadMetric) => b.load?.[m]));
	const note = $derived(
		b.kind === 'backup_job'
			? t('status.page.backups')
			: b.kind === 'error_project'
				? t('status.page.errors')
				: b.uptime != null
					? t('status.page.uptime', { p: uptimeText(b.uptime) })
					: ''
	);
</script>

<li class="flex flex-col gap-3 border-b border-border-subtle px-4 py-4 last:border-b-0 sm:px-5">
	<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
		<h3 class="min-w-0 flex-1 text-sm font-semibold break-words">{b.name}</h3>
		{#if note}
			<!-- Under the name on a phone: next to the badge it left the name no room. -->
			<span
				class="order-last basis-full text-xs text-text-tertiary tabular-nums sm:order-none sm:basis-auto"
			>
				{note}
			</span>
		{/if}
		{#if state}
			<StatusBadge tone={stateTone[state]}>{t(`status.page.state.${state}`)}</StatusBadge>
		{/if}
	</div>
	{#if bars.length}<DayBars {bars} label={b.name} />{/if}
	{#if load.length}
		<div
			class={[
				'grid gap-4',
				load.length > 1 && 'sm:grid-cols-2',
				load.length > 2 && 'lg:grid-cols-3'
			]}
		>
			{#each load as metric (metric)}
				<LoadChart {metric} points={b.load?.[metric] ?? []} {now} {zone} />
			{/each}
		</div>
	{/if}
</li>

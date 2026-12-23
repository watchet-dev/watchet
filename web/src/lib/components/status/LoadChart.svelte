<script lang="ts">
	// 24 hours of one load value of a server, 0 to 100 percent. The value under the pointer replaces the current one.
	import type { LoadMetric } from '#lib/api/types/status.js';
	import { sparkPath } from '#lib/components/common/spark.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatPercent } from '#lib/utils/format.js';
	import { loadSlots, newest, pageTime } from './public.js';

	type Props = {
		metric: LoadMetric;
		points: { ts_ms: number; value: number }[];
		now: number;
		zone: string;
	};
	let { metric, points, now, zone }: Props = $props();
	const W = 240;
	const H = 48;
	const slots = $derived(loadSlots(points, now));
	const path = $derived(
		sparkPath(
			slots.map((s) => s.value),
			W,
			H,
			100
		)
	);
	const last = $derived(newest(slots));
	let at = $state<number | null>(null);
	// Without a pointer: the last value, with its time when the server is silent since.
	const shown = $derived(at != null ? slots[at] : last?.current ? null : last);
	const percent = (v: number | null | undefined) => (v == null ? '—' : formatPercent(v / 100));

	function handleMove(e: PointerEvent & { currentTarget: HTMLElement }) {
		const r = e.currentTarget.getBoundingClientRect();
		const i = Math.round(((e.clientX - r.left) / r.width) * (slots.length - 1));
		at = Math.min(slots.length - 1, Math.max(0, i));
	}
	const name = $derived(t(`status.metric.${metric}`));
</script>

<div class="min-w-0">
	<div class="mb-1.5 flex items-baseline justify-between gap-2 text-xs">
		<span class="text-text-secondary">{name}</span>
		<span class="text-text-tertiary tabular-nums">
			{#if shown}
				{pageTime(shown.ts_ms, zone)} ·
				<span class="text-text-primary">{percent(shown.value)}</span>
			{:else if last}
				{t('status.page.now', { v: percent(last.value) })}
			{/if}
		</span>
	</div>
	{#if last}
		<div
			class="relative border-b border-border-default"
			role="img"
			aria-label="{t('status.page.load', { name })}: {last.current
				? t('status.page.now', { v: percent(last.value) })
				: `${pageTime(last.ts_ms, zone)}, ${percent(last.value)}`}"
			onpointermove={handleMove}
			onpointerleave={() => (at = null)}
		>
			<svg
				viewBox="0 0 {W} {H}"
				preserveAspectRatio="none"
				class="block h-12 w-full"
				aria-hidden="true"
			>
				<path d={path.area} fill="var(--color-chart-1)" fill-opacity="0.15" />
				<path
					d={path.line}
					fill="none"
					stroke="var(--color-chart-1)"
					stroke-width="1.5"
					stroke-linejoin="round"
					stroke-linecap="round"
					vector-effect="non-scaling-stroke"
				/>
			</svg>
			{#if at != null}
				<span
					class="pointer-events-none absolute inset-y-0 w-px bg-border-strong"
					style:left="{(at / (slots.length - 1)) * 100}%"
				></span>
			{/if}
		</div>
	{:else}
		<p class="flex h-12 items-center text-xs text-text-tertiary">{t('status.page.no_load')}</p>
	{/if}
</div>

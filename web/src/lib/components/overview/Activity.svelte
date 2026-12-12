<script lang="ts">
	// "Last 24 hours": counts and the recent notifications with delivery state (Stage 1 A.11).
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import Clock from '@lucide/svelte/icons/clock';
	import { ws } from '#lib/api/http.js';
	import type { Summary } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import ActivityRow from './ActivityRow.svelte';
	import { formatNumber } from '#lib/utils/format.js';
	import { daySum } from './summary.js';

	type Props = { summary: Summary; channels: Map<string, string>; slug: string; now: number };
	let { summary, channels, slug, now }: Props = $props();

	const day = $derived(daySum(summary.recent, now));
	const cells = $derived.by(() => {
		const out: { value: string; label: string; bad: boolean }[] = [
			{
				value: formatNumber(summary.problems.length),
				label: t('overview.day.open'),
				bad: summary.problems.length > 0
			},
			{
				value: formatNumber(day.sent) + (day.capped ? '+' : ''),
				label: t('overview.day.sent'),
				bad: false
			},
			{ value: formatNumber(day.failed), label: t('overview.day.failed'), bad: day.failed > 0 }
		];
		const b = summary.backups;
		const e = summary.errors;
		if (b?.jobs)
			out.push({
				value: t('overview.day.of', { n: formatNumber(b.ok), total: formatNumber(b.jobs) }),
				label: t('overview.day.backups'),
				bad: b.failed + b.missed > 0
			});
		else if (e)
			out.push({ value: formatNumber(e.new_24h), label: t('overview.day.errors'), bad: false });
		return out;
	});
</script>

<section class="overflow-hidden rounded-xl border border-border-subtle bg-surface">
	<header class="flex items-center gap-2.5 px-6 py-4">
		<Clock class="size-4 text-text-tertiary" />
		<h2 class="text-base leading-6 font-semibold tracking-[-0.01em]">{t('overview.day.title')}</h2>
	</header>
	<div
		class="grid border-t border-border-subtle"
		style:grid-template-columns="repeat({cells.length}, 1fr)"
	>
		{#each cells as c, i (c.label)}
			<div class={cn('px-6 py-4', i > 0 && 'border-l border-border-subtle')}>
				<p class="text-xl leading-6 font-semibold tabular-nums">{c.value}</p>
				<p
					class={cn(
						'mt-1 text-[0.8125rem] leading-5',
						c.bad ? 'text-danger' : 'text-text-tertiary'
					)}
				>
					{c.label}
				</p>
			</div>
		{/each}
	</div>
	{#if day.events.length}
		<ul>
			{#each day.events as d (d.id)}
				<ActivityRow delivery={d} channel={d.channel_id ? channels.get(d.channel_id) : undefined} />
			{/each}
		</ul>
	{:else}
		<p class="border-t border-border-subtle px-6 py-6 text-[0.8125rem] text-text-tertiary">
			{t('overview.day.quiet')}
		</p>
	{/if}
	<footer
		class="flex items-center justify-between border-t border-border-subtle px-6 py-3 text-[0.8125rem] text-text-tertiary"
	>
		<span>{day.earlier ? tn('overview.day.earlier', day.earlier) : ''}</span>
		<a
			href={ws(slug, '/notifications?tab=history')}
			class="inline-flex items-center gap-1 font-medium text-link hover:underline"
		>
			{t('overview.day.all')}<ChevronRight class="size-4" />
		</a>
	</footer>
</section>

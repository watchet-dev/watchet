<script lang="ts">
	// Release and environment shares among the stored events (the hub keeps the newest 50 per issue).
	import type { EventItem } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { distribution } from './logic.js';
	import { card } from '#lib/components/common/styles.js';

	type Props = { events: EventItem[] };
	let { events }: Props = $props();

	const groups = $derived([
		{ k: 'release', rows: distribution(events, (e) => e.release) },
		{ k: 'env', rows: distribution(events, (e) => e.environment) }
	]);
</script>

<section class="{card} space-y-4 p-5">
	<div>
		<h2 class="font-semibold">{t('errors.dist.title')}</h2>
		<p class="text-xs text-text-tertiary">{t('errors.dist.basis', { n: events.length })}</p>
	</div>
	{#each groups as g (g.k)}
		{#if g.rows.length}
			<div>
				<h3 class="mb-1.5 text-xs font-medium text-text-secondary">{t(`errors.chip.${g.k}`)}</h3>
				<ul class="space-y-1.5">
					{#each g.rows as r (r.value)}
						<li class="text-xs">
							<div class="mb-0.5 flex justify-between gap-3">
								<span class="truncate font-mono">{r.value}</span>
								<span class="text-text-tertiary tabular-nums">{r.pct}%</span>
							</div>
							<div class="h-1 overflow-hidden rounded-full bg-track">
								<div class="h-full bg-brand-blue" style:width="{r.pct}%"></div>
							</div>
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	{/each}
</section>

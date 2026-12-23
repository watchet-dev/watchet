<script lang="ts">
	// Running and planned maintenance of the page's objects (S21-WIN-1).
	import type { PublicMaintenance } from '#lib/api/types/status.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { card } from '#lib/components/common/styles.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { pageSpan } from './public.js';

	type Props = { items: PublicMaintenance[]; now: number; zone: string };
	let { items, now, zone }: Props = $props();
</script>

<section aria-labelledby="sp-maintenance">
	<h2 id="sp-maintenance" class="mb-2.5 text-base font-semibold">
		{t('status.page.maintenance')}
	</h2>
	<ul class={card}>
		{#each items as m, i (i)}
			{@const running = m.start_ms <= now}
			<li class="border-b border-border-subtle px-4 py-3.5 last:border-b-0 sm:px-5">
				<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
					<span class="text-sm font-medium tabular-nums">
						{pageSpan(m.start_ms, m.end_ms, zone)}
					</span>
					<StatusBadge tone={running ? 'info' : 'neutral'}>
						{running ? t('status.page.maintenance_now') : t('status.page.maintenance_planned')}
					</StatusBadge>
				</div>
				<p class="mt-1 text-sm break-words whitespace-pre-line text-text-secondary">
					{m.text || t('status.page.maintenance_text')}
				</p>
				<p class="mt-1 text-xs break-words text-text-tertiary">{m.objects.join(', ')}</p>
			</li>
		{/each}
	</ul>
</section>

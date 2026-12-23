<script lang="ts">
	// Incidents of the last 30 days with what the team wrote about them (S21-INC-1, S21-INC-2).
	import type { PublicIncident } from '#lib/api/types/status.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { card } from '#lib/components/common/styles.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { pageSpan, pageTime, stateTone } from './public.js';

	type Props = { items: PublicIncident[]; zone: string };
	let { items, zone }: Props = $props();
</script>

<section aria-labelledby="sp-incidents">
	<h2 id="sp-incidents" class="mb-2.5 text-base font-semibold">{t('status.page.incidents')}</h2>
	{#if items.length}
		<ol class={card}>
			{#each items as x, i (i)}
				<li class="border-b border-border-subtle px-4 py-3.5 last:border-b-0 sm:px-5">
					<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
						<h3 class="min-w-0 text-sm font-semibold break-words">{x.object}</h3>
						<StatusBadge tone={x.end_ms == null ? stateTone[x.state] : 'neutral'}>
							{t(`status.page.state.${x.state}`)}
						</StatusBadge>
					</div>
					<p class="mt-1 text-xs text-text-tertiary tabular-nums">
						{#if x.end_ms == null}
							{t('status.page.ongoing', { time: pageTime(x.start_ms, zone) })}
						{:else}
							{pageSpan(x.start_ms, x.end_ms, zone)} ·
							{t('status.page.lasted', { d: formatDurationShort(x.end_ms - x.start_ms) })}
						{/if}
					</p>
					{#if x.messages.length}
						<ol class="mt-3 flex flex-col gap-2.5 border-l border-border-strong pl-3.5">
							{#each x.messages as m, k (k)}
								<li>
									<time
										class="block text-xs text-text-tertiary tabular-nums"
										datetime={new Date(m.at_ms).toISOString()}
									>
										{pageTime(m.at_ms, zone)}
									</time>
									<p class="mt-0.5 text-sm break-words whitespace-pre-line">{m.text}</p>
								</li>
							{/each}
						</ol>
					{/if}
				</li>
			{/each}
		</ol>
	{:else}
		<p class="{card} px-4 py-3.5 text-sm text-text-tertiary sm:px-5">
			{t('status.page.no_incidents')}
		</p>
	{/if}
</section>

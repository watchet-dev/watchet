<script lang="ts">
	// Response time per uptime window (S2-UP-6): mean, median, p95, p99 of the scheduled checks.
	import type { UptimeWindow, WindowLatency } from '#lib/api/types/sites.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { latency } from './format.js';

	type Props = { windows: Record<UptimeWindow, WindowLatency | null> };
	let { windows }: Props = $props();
	const KEYS = ['h24', 'd7', 'd30', 'd90'] as const;
	const partial = $derived(KEYS.some((k) => windows[k] && windows[k].coverage < 1));
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>{t('sites.response.title')}</Card.Title>
	</Card.Header>
	<Card.Content>
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('sites.response.period')}</Table.Head>
					<Table.Head class="text-right">{t('sites.response.avg')}</Table.Head>
					<Table.Head class="text-right">{t('sites.response.p50')}</Table.Head>
					<Table.Head class="text-right">p95</Table.Head>
					<Table.Head class="text-right">p99</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each KEYS as k (k)}
					{@const w = windows[k]}
					<Table.Row>
						<Table.Cell>
							{t(`sites.response.${k}`)}{#if w && w.coverage < 1}<span
									class="text-text-muted"
									title={t('sites.response.partial_hint')}
								>
									*
								</span>{/if}
						</Table.Cell>
						<Table.Cell class="text-right font-mono tabular-nums">{latency(w?.avg_ms)}</Table.Cell>
						<Table.Cell class="text-right font-mono tabular-nums">{latency(w?.p50_ms)}</Table.Cell>
						<Table.Cell class="text-right font-mono tabular-nums">{latency(w?.p95_ms)}</Table.Cell>
						<Table.Cell class="text-right font-mono tabular-nums">{latency(w?.p99_ms)}</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		{#if partial}
			<p class="mt-3 text-xs text-text-muted">* {t('sites.response.partial_hint')}</p>
		{/if}
	</Card.Content>
</Card.Root>

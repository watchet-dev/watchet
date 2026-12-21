<script lang="ts">
	// The sites table in a card; sparklines share one y scale (docs/design/app.md "Sparkline").
	import Pager from '#lib/components/common/Pager.svelte';
	import type { SiteItem, Sparklines, UptimeDay } from '#lib/api/types/sites.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { SelectCtx } from '#lib/components/groups/selection.js';
	import SiteRow from './SiteRow.svelte';
	import type { SiteAction } from './list.js';
	import { sharedMax } from './chart.js';

	type Props = {
		sites: SiteItem[];
		spark?: Sparklines;
		days?: Record<string, UptimeDay[]>;
		ssl: Map<string, SSLTarget>;
		canWrite: boolean;
		busy: Set<string>;
		onaction: (a: SiteAction, s: SiteItem) => void;
		select?: SelectCtx;
	};
	let { sites, spark, days, ssl, canWrite, busy, onaction, select }: Props = $props();
	const max = $derived(sharedMax(spark));
	// The bars' period as loaded: every site's series has the same length.
	const nDays = $derived(Object.values(days ?? {})[0]?.length);
</script>

<Card.Root class="gap-0 py-0">
	<Pager items={sites}>
		{#snippet children(pageItems: typeof sites)}
			<Table.Root class="{select ? 'min-w-[66.5rem]' : 'min-w-[64rem]'} table-fixed">
				<Table.Header>
					<Table.Row>
						{#if select}<Table.Head class="w-10"></Table.Head>{/if}
						<Table.Head class="w-12">
							<span class="sr-only">{t('sites.col.status')}</span>
						</Table.Head>
						<Table.Head>{t('sites.col.site')}</Table.Head>
						<Table.Head class="w-52">
							{nDays ? t('sites.col.days', { n: nDays }) : t('sites.period.bars')}
						</Table.Head>
						<Table.Head class="w-24 text-right">{t('sites.col.uptime')}</Table.Head>
						<Table.Head class="w-40 text-right">{t('sites.col.response')}</Table.Head>
						<Table.Head class="w-24 text-right">{t('sites.col.ssl')}</Table.Head>
						<Table.Head class="w-20 text-right">{t('sites.col.interval')}</Table.Head>
						<Table.Head class="w-24 text-right">{t('sites.col.checked')}</Table.Head>
						{#if canWrite}<Table.Head class="w-24">
								<span class="sr-only">{t('sites.col.actions')}</span>
							</Table.Head>{/if}
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as site (site.id)}
						<SiteRow
							{site}
							spark={spark?.[site.id]?.ms ?? []}
							days={days?.[site.id]}
							{max}
							ssl={ssl.get(site.id)}
							{canWrite}
							{select}
							busy={busy.has(site.id)}
							onaction={(a: SiteAction) => onaction(a, site)}
						/>
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

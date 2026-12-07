<script lang="ts">
	// The sites table in a card; sparklines share one y scale (docs/design/app.md "Sparkline").
	import type { SiteItem, Sparklines } from '#lib/api/types/sites.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import SiteRow from './SiteRow.svelte';
	import type { SiteAction } from './list.js';
	import { sharedMax } from './chart.js';
	import { card, th } from './ui.js';

	type Props = {
		sites: SiteItem[];
		spark?: Sparklines;
		ssl: Map<string, SSLTarget>;
		canWrite: boolean;
		busy: Set<string>;
		onaction: (a: SiteAction, s: SiteItem) => void;
	};
	let { sites, spark, ssl, canWrite, busy, onaction }: Props = $props();
	const max = $derived(sharedMax(spark));
</script>

<div class="{card} overflow-hidden">
	<table class="w-full table-fixed border-collapse">
		<thead>
			<tr>
				<th class="{th} w-12"><span class="sr-only">{t('sites.col.status')}</span></th>
				<th class={th}>{t('sites.col.site')}</th>
				<th class="{th} w-28 text-right">{t('sites.col.uptime')}</th>
				<th class="{th} w-48 text-right">{t('sites.col.response')}</th>
				<th class="{th} w-28 text-right">{t('sites.col.ssl')}</th>
				<th class="{th} w-24 text-right">{t('sites.col.interval')}</th>
				<th class="{th} w-28 text-right">{t('sites.col.checked')}</th>
				{#if canWrite}<th class="{th} w-24">
						<span class="sr-only">{t('sites.col.actions')}</span>
					</th>{/if}
			</tr>
		</thead>
		<tbody>
			{#each sites as site (site.id)}
				<SiteRow
					{site}
					spark={spark?.[site.id]?.ms ?? []}
					{max}
					ssl={ssl.get(site.id)}
					{canWrite}
					busy={busy.has(site.id)}
					onaction={(a: SiteAction) => onaction(a, site)}
				/>
			{/each}
		</tbody>
	</table>
</div>

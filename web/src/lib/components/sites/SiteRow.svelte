<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	// One monitor row (docs/design/app.md "Monitor row"): status, name and target (a type badge for
	// TCP, ping and DNS), 24 h uptime,
	// latency with sparkline, SSL days, interval, last check, actions. Whole row opens the site.
	import { page } from '$app/state';
	import BellOff from '@lucide/svelte/icons/bell-off';
	import { ws } from '#lib/api/http.js';
	import type { SiteItem, UptimeDay } from '#lib/api/types/sites.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import DaysLeft from '#lib/components/ssl/DaysLeft.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Sparkline from '#lib/components/common/Sparkline.svelte';
	import { isMuted } from '#lib/components/common/mute.js';
	import RowCheck from '#lib/components/groups/RowCheck.svelte';
	import type { SelectCtx } from '#lib/components/groups/selection.js';
	import SiteRowMenu from './SiteRowMenu.svelte';
	import type { SiteAction } from './list.js';
	import { toneColor } from './chart.js';
	import { ago, interval, latency, pct, siteTarget, siteTone } from './format.js';
	import SiteTags from './SiteTags.svelte';
	import UptimeBars from './UptimeBars.svelte';

	type Props = {
		site: SiteItem;
		spark: (number | null)[];
		days?: UptimeDay[];
		max: number;
		ssl?: SSLTarget;
		canWrite: boolean;
		busy: boolean;
		onaction: (a: SiteAction) => void;
		select?: SelectCtx;
	};
	let { site, spark, days, max, ssl, canWrite, busy, onaction, select }: Props = $props();
	const tone = $derived(siteTone[site.status]);
	const muted = $derived(isMuted(site.muted_until_ms));
	const href = $derived(ws(page.params.slug ?? '', `/sites/${site.id}`));
	const edge = $derived(
		site.status === 'down'
			? 'shadow-[inset_3px_0_var(--color-danger)]'
			: site.status === 'degraded'
				? 'shadow-[inset_3px_0_var(--color-warning)]'
				: ''
	);
</script>

<!-- The name link stretches over the row (whole-row click, docs/design/app.md "Data table"). -->
<Table.Row class="group relative tabular-nums">
	{#if select}
		<Table.Cell class="w-10 {edge}">
			<RowCheck ctx={select} id={site.id} name={site.name} />
		</Table.Cell>
	{/if}
	<Table.Cell class="w-7 {select ? '' : edge}">
		<StatusDot {tone} pulse label={t(`sites.status.${site.status}`)} />
	</Table.Cell>
	<Table.Cell class="max-w-0">
		<a {href} class="block truncate leading-5 font-semibold after:absolute after:inset-0">
			{site.name}
			{#if muted}<BellOff
					class="ml-1 inline size-3.5 text-text-muted"
					aria-label={t('common.mute.muted')}
				/>{/if}
		</a>
		<span class="flex items-center gap-2 overflow-hidden">
			{#if site.type !== 'http'}
				<Badge variant="outline" class="h-4 px-1 text-[0.625rem] leading-3">
					{t(`sites.type.${site.type}`)}
				</Badge>
			{/if}
			<span class="truncate font-mono text-[0.6875rem] leading-4 text-text-muted">
				{siteTarget(site)}
			</span>
			<SiteTags tags={site.tags} class="shrink-0 flex-nowrap" />
		</span>
	</Table.Cell>
	<Table.Cell>
		<!-- Above the row link, so the bars keep their day tooltip. -->
		<div class="relative z-10">
			{#if days?.length}<UptimeBars {days} compact />{:else}<div
					class="h-5 rounded-xs bg-track"
				></div>{/if}
		</div>
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if site.uptime_24h == null}<span class="text-text-muted">—</span>
		{:else}{pct(site.uptime_24h)}<span class="ml-0.5 text-text-muted">%</span>{/if}
	</Table.Cell>
	<Table.Cell class="text-right">
		<div class="flex items-center justify-end gap-3">
			{#if site.paused}
				<span class="text-text-muted">{t('sites.status.paused')}</span>
			{:else}
				<span class:text-danger={site.last_ok === false}>
					{site.last_ok === false && site.last_status_code
						? site.last_status_code
						: latency(site.last_latency_ms)}
				</span>
				<Sparkline
					values={spark}
					{max}
					fill={false}
					width={72}
					height={22}
					color={tone === 'ok' || tone === 'neutral' ? 'var(--color-brand-blue)' : toneColor[tone]}
				/>
			{/if}
		</div>
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if ssl}<DaysLeft target={ssl} />{:else}<span class="text-text-muted">—</span>{/if}
	</Table.Cell>
	<Table.Cell class="text-right text-text-tertiary">{interval(site.interval_s)}</Table.Cell>
	<Table.Cell class="text-right text-text-tertiary" title={formatStamp(site.last_check_ms)}>
		{ago(site.last_check_ms)}
	</Table.Cell>
	{#if canWrite}
		<Table.Cell class="w-20">
			<div class="relative z-10 opacity-0 group-focus-within:opacity-100 group-hover:opacity-100">
				<SiteRowMenu {site} {busy} {onaction} />
			</div>
		</Table.Cell>
	{/if}
</Table.Row>

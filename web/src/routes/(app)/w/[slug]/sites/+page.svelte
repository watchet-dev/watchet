<script lang="ts">
	// /w/[slug]/sites. The list polls every 15 s,
	// sparklines and SSL every 60 s. `?status=` selects the status filter.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { SvelteSet } from 'svelte/reactivity';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import Globe from '@lucide/svelte/icons/globe';
	import Plus from '@lucide/svelte/icons/plus';
	import { ApiError } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SiteItem } from '#lib/api/types/sites.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import StoppedReports from '#lib/components/reports/StoppedReports.svelte';
	import GroupedList from '#lib/components/groups/GroupedList.svelte';
	import SiteSheet from '#lib/components/sites/SiteSheet.svelte';
	import SitesStats from '#lib/components/sites/SitesStats.svelte';
	import SitesTable from '#lib/components/sites/SitesTable.svelte';
	import SitesTabs from '#lib/components/sites/SitesTabs.svelte';
	import SitesToolbar from '#lib/components/sites/SitesToolbar.svelte';
	import {
		listSites,
		listSsl,
		siteActions,
		sparklines,
		uptimeDays
	} from '#lib/components/sites/api.js';
	import { summarize } from '#lib/components/sites/chart.js';
	import { checkDetail } from '#lib/components/sites/check.js';
	import {
		barDays,
		trendHours,
		type BarRange,
		type TrendRange
	} from '#lib/components/sites/periods.js';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import {
		countByStatus,
		filterSites,
		isFilter,
		type SiteAction,
		type StatusFilter
	} from '#lib/components/sites/list.js';
	import { needsAttention } from '#lib/components/ssl/state.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'sites.manage'));
	const act = $derived(siteActions(slug));

	let sort = $state<'name' | 'status'>('status');
	let q = $state('');
	const param = $derived(page.url.searchParams.get('status'));
	const status = $derived<StatusFilter>(isFilter(param) ? param : 'all');

	function setStatus(v: StatusFilter) {
		const u = new URL(page.url.href);
		if (v === 'all') u.searchParams.delete('status');
		else u.searchParams.set('status', v);
		void goto(u, { replace: true, reset: false });
	}

	const sites = poll((signal) => listSites(slug, sort, signal), 15_000);
	$effect(() => sites.start());

	// The polls read the picked periods synchronously, so a new pick restarts them.
	let trend = $state<TrendRange>('24h');
	let bars = $state<BarRange>('30d');
	const idKey = $derived((sites.data ?? []).map((s) => s.id).join(','));
	const spark = poll(
		(signal) =>
			idKey ? sparklines(slug, idKey.split(','), trendHours[trend], signal) : Promise.resolve({}),
		60_000
	);
	$effect(() => spark.start());

	// Daily bars change once a day; every 5 min is enough.
	const days = poll(
		(signal) => uptimeDays(slug, idKey ? idKey.split(',') : [], barDays[bars], signal),
		300_000
	);
	$effect(() => days.start());

	const ssl = poll((signal) => listSsl(slug, signal), 60_000);
	$effect(() => ssl.start());

	const items = $derived(sites.data ?? []);
	const shown = $derived(filterSites(items, status, q));
	const counts = $derived(countByStatus(items));
	const sum = $derived(summarize(items, spark.data));
	const sslBySite = $derived(
		new Map((ssl.data ?? []).flatMap((x) => x.sites.map((s) => [s.id, x] as const)))
	);
	const certs = $derived(ssl.data ? ssl.data.filter(needsAttention).length : null);
	const warnDays = $derived(auth.me?.thresholds.ssl_warn_d ?? 14);

	let sheetOpen = $state(false);
	let editId = $state<string | null>(null);
	let delSite = $state<SiteItem | null>(null);
	let delOpen = $state(false);
	let notice = $state<ApiError | null>(null);
	const busy = new SvelteSet<string>();

	function openSheet(id: string | null) {
		editId = id;
		sheetOpen = true;
	}

	async function handleAction(a: SiteAction, s: SiteItem) {
		if (a === 'edit') return openSheet(s.id);
		if (a === 'delete') {
			delSite = s;
			delOpen = true;
			return;
		}
		busy.add(s.id);
		notice = null;
		try {
			if (a === 'check') {
				const r = await act.checkNow(s.id);
				if (r.ok) toast.success(t('sites.check.ok', { name: s.name }), checkDetail(r));
				else toast.error(t('sites.check.failed', { name: s.name }), checkDetail(r));
			} else if (a === 'pause') await act.pause(s.id);
			else await act.resume(s.id);
			await sites.refresh();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			notice = e;
		} finally {
			busy.delete(s.id);
		}
	}

	async function handleDelete() {
		if (!delSite) return;
		await act.remove(delSite.id);
		await sites.refresh();
	}
</script>

<PageHeader title={t('sites.title')} subtitle={sites.data ? tn('sites.count', items.length) : null}>
	{#snippet actions()}
		{#if canWrite}
			<Button onclick={() => openSheet(null)}><Plus />{t('sites.add')}</Button>
		{/if}
	{/snippet}
</PageHeader>

<SitesTabs
	{slug}
	active="sites"
	sites={sites.data ? items.length : undefined}
	certs={ssl.data?.length}
	warn={!!certs}
/>

{#if sites.error && !sites.data}
	<ErrorState error={sites.error} onretry={sites.refresh} />
{:else if !sites.data}
	<div class="grid grid-cols-4 gap-4">
		{#each [0, 1, 2, 3] as i (i)}<Skeleton class="h-[6.625rem] rounded-xl" />{/each}
	</div>
	<div class="mt-5 flex flex-col gap-2">
		{#each [0, 1, 2, 3, 4] as i (i)}<Skeleton class="h-12" />{/each}
	</div>
{:else if items.length === 0}
	<EmptyState icon={Globe} title={t('sites.empty.title')} text={t('sites.empty.text')}>
		{#snippet actions()}
			{#if canWrite}
				<Button onclick={() => openSheet(null)}><Plus />{t('sites.add')}</Button>
			{/if}
		{/snippet}
	</EmptyState>
{:else}
	<SitesStats {sum} {certs} {warnDays} {trend} />
	<div class="mt-5 flex flex-col gap-4">
		{#if sites.error}<ErrorState error={sites.error} onretry={sites.refresh} />{/if}
		{#if notice}
			<Alert.Root variant="destructive">
				<CircleAlert />
				<Alert.Description>{errorMessage(notice, 'sites')}</Alert.Description>
				<Alert.Action>
					<Button variant="ghost" size="sm" onclick={() => (notice = null)}>
						{t('sites.dismiss')}
					</Button>
				</Alert.Action>
			</Alert.Root>
		{/if}
		<SitesToolbar
			bind:q
			bind:status={() => status, setStatus}
			bind:sort
			bind:bars
			bind:trend
			{counts}
		/>
		{#if shown.length}
			<GroupedList
				cfg={{ kind: 'sites', slug, label: (s: SiteItem) => s.name }}
				items={shown}
				onrefresh={sites.refresh}
			>
				{#snippet children(rows, select)}
					<SitesTable
						sites={rows}
						spark={spark.data}
						days={days.data}
						ssl={sslBySite}
						{canWrite}
						{busy}
						{select}
						onaction={handleAction}
					/>
				{/snippet}
			</GroupedList>
		{:else}
			<p class="py-10 text-center text-sm text-text-tertiary">{t('sites.filter.none')}</p>
		{/if}
	</div>
{/if}

{#if canWrite}
	<SiteSheet bind:open={sheetOpen} {slug} siteId={editId} onsaved={() => void sites.refresh()} />
	<ConfirmDialog
		scope="sites"
		bind:open={delOpen}
		title={t('sites.delete.title', { name: delSite?.name ?? '' })}
		description={t('sites.delete.text')}
		confirmLabel={t('sites.delete.confirm')}
		onconfirm={handleDelete}
	>
		<StoppedReports {slug} sites={delSite ? [delSite.id] : []} />
	</ConfirmDialog>
{/if}

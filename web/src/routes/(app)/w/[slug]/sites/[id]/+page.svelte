<script lang="ts">
	import BackLink from '#lib/components/common/BackLink.svelte';
	import { formatStamp } from '#lib/utils/time.js';
	// /w/[slug]/sites/[id]. The site and its last
	// checks poll every 5 s; uptime, latency and incidents poll in their own cards.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import CircleDashed from '@lucide/svelte/icons/circle-dashed';
	import PauseCircle from '@lucide/svelte/icons/circle-pause';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { CheckResult, Site } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { isMuted } from '#lib/components/common/mute.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import MaintenanceChip from '#lib/components/maintenance/MaintenanceChip.svelte';
	import ChecksCard from '#lib/components/sites/ChecksCard.svelte';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import StoppedReports from '#lib/components/reports/StoppedReports.svelte';
	import IncidentsCard from '#lib/components/sites/IncidentsCard.svelte';
	import LatencyCard from '#lib/components/sites/LatencyCard.svelte';
	import SiteActions from '#lib/components/sites/SiteActions.svelte';
	import SiteConfigCard from '#lib/components/sites/SiteConfigCard.svelte';
	import SiteSheet from '#lib/components/sites/SiteSheet.svelte';
	import SiteTags from '#lib/components/sites/SiteTags.svelte';
	import SslChip from '#lib/components/sites/SslChip.svelte';
	import TestResult from '#lib/components/sites/TestResult.svelte';
	import UptimeCard from '#lib/components/sites/UptimeCard.svelte';
	import { siteActions } from '#lib/components/sites/api.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import {
		ago,
		bareUrl,
		duration,
		interval,
		PING_UNAVAILABLE,
		safeHref,
		siteTarget,
		siteTone
	} from '#lib/components/sites/format.js';
	import { reasonText } from '#lib/components/sites/conditions.js';
	import type { SiteAction } from '#lib/components/sites/list.js';

	const slug = $derived(page.params.slug ?? '');
	const id = $derived(page.params.id ?? '');
	const canWrite = $derived(auth.can(slug, 'sites.manage'));
	const act = $derived(siteActions(slug));

	const res = poll((signal) => api.get<Site>(ws(slug, `/sites/${id}`), { signal }), 5_000);
	$effect(() => res.start());
	const site = $derived(res.data?.id === id ? res.data : undefined);

	let busy = $state<SiteAction | 'mute' | null>(null);
	let notice = $state<ApiError | null>(null);
	let result = $state<CheckResult | null>(null);
	let sheetOpen = $state(false);
	let delOpen = $state(false);

	async function run(kind: SiteAction | 'mute', fn: () => Promise<unknown>) {
		busy = kind;
		notice = null;
		try {
			await fn();
			await res.refresh();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			notice = e;
		} finally {
			busy = null;
		}
	}

	function handleAction(a: SiteAction) {
		if (a === 'edit') sheetOpen = true;
		else if (a === 'delete') delOpen = true;
		else if (a === 'check') void run(a, async () => (result = await act.checkNow(id)));
		else if (a === 'pause') void run(a, () => act.pause(id));
		else void run(a, () => act.resume(id));
	}

	async function handleDelete() {
		await act.remove(id);
		await goto(ws(slug, '/sites'));
	}
</script>

<svelte:head>
	{#if site}<title>{site.name} · Watchet</title>{/if}
</svelte:head>

<a
	href={ws(slug, '/sites')}
	class="mb-3 inline-flex items-center gap-1.5 text-[0.8125rem] text-text-tertiary hover:text-text-primary"
>
	<ArrowLeft class="size-3.5" />{t('sites.title')}
</a>

{#if res.error && !site}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !site}
	<Skeleton class="mb-6 h-14 w-1/2" />
	<div class="grid grid-cols-4 gap-4">
		{#each [0, 1, 2, 3] as i (i)}<Skeleton class="h-[5.625rem] rounded-xl" />{/each}
	</div>
{:else}
	<!-- Page header with a status badge and a meta line, which common/PageHeader does not take. -->
	<header class="mb-6 flex flex-wrap items-start gap-4">
		<div class="min-w-48 flex-1">
			<div class="flex items-center gap-3">
				<BackLink href={ws(slug, '/sites')} />
				<h1 class="-ml-1 truncate text-2xl leading-8 font-semibold tracking-[-0.02em]">
					{site.name}
				</h1>
				<span title={formatStamp(site.status_since_ms)}>
					<StatusBadge tone={siteTone[site.status]}>
						{t(
							`sites.status.${site.status}`
						)}{#if site.status_since_ms && site.status !== 'unknown'}
							· {t('sites.for', { d: duration(Date.now() - site.status_since_ms) })}{/if}
					</StatusBadge>
				</span>
				<MaintenanceChip {slug} type="site" {id} />
			</div>
			<div class="mt-1 flex flex-wrap items-center gap-x-3 text-xs text-text-tertiary">
				{#if site.type !== 'http'}
					<Badge variant="outline">{t(`sites.type.${site.type}`)}</Badge>
					<span class="font-mono">{siteTarget(site)}</span>
				{:else if safeHref(site.url)}
					<a
						href={safeHref(site.url)}
						target="_blank"
						rel="noopener noreferrer"
						class="font-mono text-link hover:underline"
					>
						{bareUrl(site.url)}
					</a>
				{:else}<span class="font-mono">{bareUrl(site.url)}</span>{/if}
				<span>{t('sites.meta.every', { i: interval(site.interval_s) })}</span>
				<span title={formatStamp(site.last_check_ms)}>
					{t('sites.meta.checked', { ago: ago(site.last_check_ms) })}
				</span>
				{#if site.ssl_target_id}<SslChip
						{slug}
						targetId={site.ssl_target_id}
						rev={site.updated}
					/>{/if}
				{#if isMuted(site.muted_until_ms)}
					<span title={formatStamp(site.muted_until_ms)}>{t('common.mute.muted')}</span>
				{/if}
				<SiteTags tags={site.tags} />
			</div>
		</div>
		{#if canWrite}
			<div class="ml-auto flex flex-wrap items-center justify-end gap-2">
				<SiteActions
					{site}
					{busy}
					onaction={handleAction}
					onmute={(until: number | null) => void run('mute', () => act.mute(id, until))}
				/>
			</div>
		{/if}
	</header>

	<div class="flex flex-col gap-5">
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
		{#if result}<TestResult {result} />{/if}
		{#if site.paused}
			<Alert.Root>
				<PauseCircle />
				<Alert.Description>{t('sites.banner.paused')}</Alert.Description>
			</Alert.Root>
		{:else if site.status === 'unknown'}
			<Alert.Root>
				<CircleDashed />
				<Alert.Description>{t('sites.banner.waiting')}</Alert.Description>
			</Alert.Root>
		{/if}
		{#if site.type === 'ping' && site.last_error === PING_UNAVAILABLE}
			<Alert.Root>
				<CircleAlert />
				<Alert.Description>{t('sites.banner.ping_unavailable')}</Alert.Description>
			</Alert.Root>
		{:else if site.last_ok === false && site.last_error}
			<Alert.Root variant="destructive">
				<CircleAlert />
				<Alert.Description>{reasonText(site.last_error)}</Alert.Description>
			</Alert.Root>
		{/if}

		{#key id}
			<UptimeCard {slug} {id} />
			<LatencyCard {slug} {id} current={site.last_latency_ms} />
			<IncidentsCard {slug} {id} canWrite={auth.isDeveloper(slug)} />
			<ChecksCard {slug} {id} http={site.type === 'http'} />
		{/key}
		<SiteConfigCard {site} />
	</div>

	{#if canWrite}
		<SiteSheet bind:open={sheetOpen} {slug} siteId={id} onsaved={() => void res.refresh()} />
		<ConfirmDialog
			scope="sites"
			bind:open={delOpen}
			title={t('sites.delete.title', { name: site.name })}
			description={t('sites.delete.text')}
			confirmLabel={t('sites.delete.confirm')}
			onconfirm={handleDelete}
		>
			<StoppedReports {slug} sites={[id]} />
		</ConfirmDialog>
	{/if}
{/if}

<script lang="ts">
	// /w/[slug]/ssl: certificates of the sites and of
	// standalone hosts, sorted by days left (the API's order). Polls every 15 s. `?state=` selects
	// the state filter.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { SvelteSet } from 'svelte/reactivity';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import Plus from '@lucide/svelte/icons/plus';
	import ShieldCheck from '@lucide/svelte/icons/shield-check';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import GroupedList from '#lib/components/groups/GroupedList.svelte';
	import SitesTabs from '#lib/components/sites/SitesTabs.svelte';
	import { listSsl } from '#lib/components/sites/api.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import SslDetails from '#lib/components/ssl/SslDetails.svelte';
	import SslSheet from '#lib/components/ssl/SslSheet.svelte';
	import SslTable from '#lib/components/ssl/SslTable.svelte';
	import SslToolbar from '#lib/components/ssl/SslToolbar.svelte';
	import {
		countSslByState,
		filterSsl,
		isSslFilter,
		type SslFilter
	} from '#lib/components/ssl/list.js';
	import { needsAttention, type SslAction } from '#lib/components/ssl/state.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'sites.manage'));

	let q = $state('');
	const param = $derived(page.url.searchParams.get('state'));
	const filter = $derived<SslFilter>(isSslFilter(param) ? param : 'all');

	function setFilter(v: SslFilter) {
		const u = new URL(page.url.href);
		if (v === 'all') u.searchParams.delete('state');
		else u.searchParams.set('state', v);
		void goto(u, { replace: true, reset: false });
	}

	const res = poll((signal) => listSsl(slug, signal), 15_000);
	$effect(() => res.start());
	const items = $derived(res.data ?? []);
	const shown = $derived(filterSsl(items, filter, q));
	const counts = $derived(countSslByState(items));
	const attention = $derived(items.filter(needsAttention).length);

	let sheetOpen = $state(false);
	let editing = $state<SSLTarget | null>(null);
	let delTarget = $state<SSLTarget | null>(null);
	let delOpen = $state(false);
	let notice = $state<ApiError | null>(null);
	const busy = new SvelteSet<string>();
	// The details sheet follows the polled list, so it shows the latest check.
	let detailId = $state<string | null>(null);
	const detail = $derived(items.find((x) => x.id === detailId));

	function openSheet(x: SSLTarget | null) {
		editing = x;
		sheetOpen = true;
	}

	async function handleAction(a: SslAction, x: SSLTarget) {
		if (a === 'details') {
			detailId = x.id;
			return;
		}
		if (a === 'edit') return openSheet(x);
		if (a === 'delete') {
			delTarget = x;
			delOpen = true;
			return;
		}
		busy.add(x.id);
		notice = null;
		try {
			await api.post<SSLTarget>(ws(slug, `/ssl/${x.id}/check-now`));
			await res.refresh();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			notice = e;
		} finally {
			busy.delete(x.id);
		}
	}

	async function handleDelete() {
		if (!delTarget) return;
		await api.del(ws(slug, `/ssl/${delTarget.id}`));
		await res.refresh();
	}
</script>

<PageHeader
	title={t('ssl.title')}
	subtitle={res.data
		? attention
			? tn('ssl.attention', attention)
			: tn('ssl.count', items.length)
		: undefined}
>
	{#snippet actions()}
		{#if canWrite}
			<Button onclick={() => openSheet(null)}><Plus />{t('ssl.add')}</Button>
		{/if}
	{/snippet}
</PageHeader>

<SitesTabs {slug} active="ssl" certs={res.data ? items.length : undefined} warn={attention > 0} />

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<Skeleton rows={5} height={48} label={t('ssl.title')} />
{:else if items.length === 0}
	<EmptyState icon={ShieldCheck} title={t('ssl.empty.title')} text={t('ssl.empty.text')}>
		{#snippet actions()}
			{#if canWrite}
				<Button onclick={() => openSheet(null)}><Plus />{t('ssl.add')}</Button>
			{/if}
		{/snippet}
	</EmptyState>
{:else}
	<div class="flex flex-col gap-4">
		{#if res.error}<ErrorState error={res.error} onretry={res.refresh} />{/if}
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
		<SslToolbar bind:q bind:filter={() => filter, setFilter} {counts} />
		{#if shown.length}
			<GroupedList
				cfg={{
					kind: 'ssl',
					slug,
					label: (x: SSLTarget) => x.host,
					selectable: (x: SSLTarget) => !x.auto_created
				}}
				items={shown}
				onrefresh={res.refresh}
			>
				{#snippet children(rows, select)}
					<SslTable {slug} items={rows} {canWrite} {busy} {select} onaction={handleAction} />
				{/snippet}
			</GroupedList>
		{:else}
			<p class="py-10 text-center text-sm text-text-tertiary">{t('ssl.filter.none')}</p>
		{/if}
	</div>
{/if}

{#if detail}
	<SslDetails {slug} x={detail} onClose={() => (detailId = null)} />
{/if}
{#if canWrite}
	<SslSheet bind:open={sheetOpen} {slug} target={editing} onsaved={() => void res.refresh()} />
	<ConfirmDialog
		scope="sites"
		bind:open={delOpen}
		title={t('ssl.delete.title', { host: delTarget?.host ?? '' })}
		description={t('ssl.delete.text')}
		confirmLabel={t('ssl.delete.confirm')}
		onconfirm={handleDelete}
	/>
{/if}

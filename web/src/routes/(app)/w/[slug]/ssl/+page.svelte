<script lang="ts">
	// /w/[slug]/ssl (docs/spec/stage-2-sites.md, UI "/ssl"): certificates of the sites and of
	// standalone hosts, sorted by days left (the API's order). Polls every 15 s.
	import { page } from '$app/state';
	import { SvelteSet } from 'svelte/reactivity';
	import Plus from '@lucide/svelte/icons/plus';
	import ShieldCheck from '@lucide/svelte/icons/shield-check';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ConfirmDialog from '#lib/components/sites/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/sites/EmptyState.svelte';
	import ErrorCallout from '#lib/components/sites/ErrorCallout.svelte';
	import PageHeader from '#lib/components/sites/PageHeader.svelte';
	import SitesTabs from '#lib/components/sites/SitesTabs.svelte';
	import Skeleton from '#lib/components/sites/Skeleton.svelte';
	import { listSsl } from '#lib/components/sites/api.js';
	import { btn } from '#lib/components/sites/ui.js';
	import SslSheet from '#lib/components/ssl/SslSheet.svelte';
	import SslTable from '#lib/components/ssl/SslTable.svelte';
	import { needsAttention, type SslAction } from '#lib/components/ssl/state.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.role(slug) === 'developer');

	const res = poll((signal) => listSsl(slug, signal), 15_000);
	$effect(() => res.start());
	const items = $derived(res.data ?? []);
	const attention = $derived(items.filter(needsAttention).length);

	let sheetOpen = $state(false);
	let editing = $state<SSLTarget | null>(null);
	let delTarget = $state<SSLTarget | null>(null);
	let delOpen = $state(false);
	let notice = $state<ApiError | null>(null);
	const busy = new SvelteSet<string>();

	function openSheet(x: SSLTarget | null) {
		editing = x;
		sheetOpen = true;
	}

	async function handleAction(a: SslAction, x: SSLTarget) {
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
	description={res.data
		? attention
			? tn('ssl.attention', attention)
			: tn('ssl.count', items.length)
		: undefined}
>
	{#snippet actions()}
		{#if canWrite}
			<button type="button" class={btn('primary')} onclick={() => openSheet(null)}>
				<Plus class="size-4" />{t('ssl.add')}
			</button>
		{/if}
	{/snippet}
</PageHeader>

<SitesTabs {slug} active="ssl" certs={res.data ? items.length : undefined} warn={attention > 0} />

{#if res.error && !res.data}
	<ErrorCallout error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<div class="flex flex-col gap-2">
		{#each [0, 1, 2, 3, 4] as i (i)}<Skeleton class="h-12" />{/each}
	</div>
{:else if items.length === 0}
	<EmptyState icon={ShieldCheck} title={t('ssl.empty.title')} text={t('ssl.empty.text')}>
		{#snippet action()}
			{#if canWrite}
				<button type="button" class={btn('primary')} onclick={() => openSheet(null)}>
					<Plus class="size-4" />{t('ssl.add')}
				</button>
			{/if}
		{/snippet}
	</EmptyState>
{:else}
	<div class="flex flex-col gap-4">
		{#if res.error}<ErrorCallout error={res.error} onretry={res.refresh} />{/if}
		{#if notice}<ErrorCallout error={notice} ondismiss={() => (notice = null)} />{/if}
		<SslTable {slug} {items} {canWrite} {busy} onaction={handleAction} />
	</div>
{/if}

{#if canWrite}
	<SslSheet bind:open={sheetOpen} {slug} target={editing} onsaved={() => void res.refresh()} />
	<ConfirmDialog
		bind:open={delOpen}
		title={t('ssl.delete.title', { host: delTarget?.host ?? '' })}
		text={t('ssl.delete.text')}
		confirmLabel={t('ssl.delete.confirm')}
		onconfirm={handleDelete}
	/>
{/if}

<script lang="ts">
	// /w/[slug]/status-pages (S21-UI-1): the workspace's public status pages. Only holders of status.manage
	// change them.
	import { page } from '$app/state';
	import MonitorCheck from '@lucide/svelte/icons/monitor-check';
	import Plus from '@lucide/svelte/icons/plus';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { StatusPage } from '#lib/api/types/status.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { statusActions } from '#lib/components/status/api.js';
	import PageCard from '#lib/components/status/PageCard.svelte';
	import PageSheet from '#lib/components/status/PageSheet.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'status.manage'));
	const act = $derived(statusActions(slug));
	const res = poll((signal) => act.overview(signal), 30_000);
	$effect(() => res.start());

	const full = $derived(!!res.data && res.data.items.length >= res.data.limit);

	let formOpen = $state(false);
	let edited = $state.raw<StatusPage | null>(null);
	let deleting = $state.raw<StatusPage | null>(null);

	function handleForm(p: StatusPage | null) {
		edited = p;
		formOpen = true;
	}
	function handleSaved(wasEdit: boolean) {
		toast.success(t(wasEdit ? 'status.toast.saved' : 'status.toast.created'));
		void res.refresh();
	}
	async function handleDelete() {
		if (!deleting) return;
		await act.remove(deleting.id);
		toast.success(t('status.toast.deleted'));
		void res.refresh();
	}
</script>

{#snippet add()}
	{#if canWrite && res.data}
		<Button disabled={full} onclick={() => handleForm(null)}><Plus />{t('status.add')}</Button>
	{/if}
{/snippet}

<PageHeader title={t('nav.status')} subtitle={t('status.subtitle')} actions={add} />

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<Skeleton class="h-56 rounded-xl" />
{:else}
	<div class="flex flex-col gap-5">
		{#if res.error}<ErrorState error={res.error} onretry={res.refresh} />{/if}
		{#each res.data.items as p (p.id)}
			<PageCard
				page={p}
				{canWrite}
				onedit={handleForm}
				ondelete={(x: StatusPage) => (deleting = x)}
			/>
		{:else}
			<EmptyState
				icon={MonitorCheck}
				title={t('status.empty.title')}
				text={t('status.empty.text')}
			/>
		{/each}
		{#if canWrite && full}
			<p class="text-xs text-text-tertiary">{t('status.limit', { n: res.data.limit })}</p>
		{/if}
	</div>
{/if}

{#if canWrite && res.data}
	<PageSheet
		bind:open={formOpen}
		{slug}
		page={edited}
		objects={res.data.objects}
		onsaved={handleSaved}
	/>
	<ConfirmDialog
		scope="status"
		bind:open={() => deleting != null, (v) => (deleting = v ? deleting : null)}
		title={t('status.delete.title')}
		description={t('status.delete.text')}
		confirmLabel={t('common.delete')}
		onconfirm={handleDelete}
	/>
{/if}

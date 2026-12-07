<script lang="ts">
	// Admin → Workspaces (stage-0 spec, UI): list, create, rename, suspend/resume, delete/restore.
	import Building from '@lucide/svelte/icons/building-2';
	import Plus from '@lucide/svelte/icons/plus';
	import { all, api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Segmented from '#lib/components/admin/Segmented.svelte';
	import WorkspaceDialog from '#lib/components/admin/WorkspaceDialog.svelte';
	import WorkspacesTable from '#lib/components/admin/WorkspacesTable.svelte';
	import type { Transition } from '#lib/components/admin/status.js';
	import Button from '#lib/components/settings/Button.svelte';
	import ConfirmDialog from '#lib/components/settings/ConfirmDialog.svelte';
	import Empty from '#lib/components/settings/Empty.svelte';
	import ErrorCallout from '#lib/components/settings/ErrorCallout.svelte';
	import PageHeader from '#lib/components/settings/PageHeader.svelte';
	import Skeleton from '#lib/components/settings/Skeleton.svelte';
	import { card } from '#lib/components/settings/table.js';
	import { toast } from '#lib/components/settings/toast.svelte.js';

	const list = poll(() => all<Workspace>('/workspaces'), 30_000);
	$effect(() => list.start());

	let filter = $state('all');
	const items = $derived((list.data ?? []).filter((w) => filter === 'all' || w.status === filter));
	const count = (s: string) => (list.data ?? []).filter((w) => w.status === s).length;
	const filters = $derived([
		{ id: 'all', label: t('admin.ws.filter_all'), count: list.data?.length },
		{ id: 'active', label: t('admin.ws.status.active'), count: count('active') },
		{ id: 'suspended', label: t('admin.ws.status.suspended'), count: count('suspended') },
		{ id: 'deleted', label: t('admin.ws.status.deleted'), count: count('deleted') }
	]);

	let formOpen = $state(false);
	let editing = $state<Workspace | null>(null);
	let pending = $state<{ w: Workspace; tr: Transition } | null>(null);
	let confirmOpen = $state(false);

	function handleCreate() {
		editing = null;
		formOpen = true;
	}
	function handleRename(w: Workspace) {
		editing = w;
		formOpen = true;
	}
	function handleTransition(w: Workspace, tr: Transition) {
		pending = { w, tr };
		confirmOpen = true;
	}
	async function handleConfirm(token: string | undefined) {
		if (!pending) return;
		const { w, tr } = pending;
		await api.post<Workspace>(`/workspaces/${encodeURIComponent(w.id)}/${tr}`, undefined, {
			confirm: token
		});
		toast.success(t(`admin.ws.done.${tr}`, { name: w.name }));
		void list.refresh();
	}
</script>

<div class="max-w-[1440px]">
	<PageHeader title={t('admin.ws.title')} description={t('admin.ws.subtitle')}>
		{#snippet actions()}
			<Button variant="primary" onclick={handleCreate}>
				<Plus class="size-3.5" />{t('admin.ws.create')}
			</Button>
		{/snippet}
	</PageHeader>

	{#if list.loading && !list.data}
		<Skeleton rows={5} />
	{:else if list.error && !list.data}
		<ErrorCallout error={list.error} onretry={list.refresh} />
	{:else if list.data && list.data.length === 0}
		<div class={card}>
			<Empty icon={Building} title={t('admin.ws.empty')} text={t('admin.ws.empty_text')}>
				{#snippet action()}
					<Button variant="primary" onclick={handleCreate}>{t('admin.ws.create')}</Button>
				{/snippet}
			</Empty>
		</div>
	{:else if list.data}
		<div class="mb-4"><Segmented items={filters} bind:value={filter} /></div>
		{#if items.length === 0}
			<div class={card}><Empty icon={Building} title={t('admin.ws.empty_filter')} /></div>
		{:else}
			<WorkspacesTable {items} onrename={handleRename} ontransition={handleTransition} />
		{/if}
	{/if}
</div>

<WorkspaceDialog bind:open={formOpen} workspace={editing} onsaved={() => void list.refresh()} />
{#if pending}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t(`admin.ws.confirm.${pending.tr}_title`, { name: pending.w.name })}
		description={t(`admin.ws.confirm.${pending.tr}_text`)}
		confirmLabel={t(`admin.ws.${pending.tr}`)}
		tone={pending.tr === 'delete' || pending.tr === 'suspend' ? 'danger' : 'success'}
		confirmAction={{ action: `workspace.${pending.tr}`, target: pending.w.id }}
		onconfirm={handleConfirm}
	/>
{/if}

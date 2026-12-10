<script lang="ts">
	// Admin → Workspaces (stage-0 spec, UI; S6): list, create, rename, suspend/resume, delete/restore,
	// new-workspace invites, ownership transfer and the emergency ownership invite.
	import Building from '@lucide/svelte/icons/building-2';
	import Plus from '@lucide/svelte/icons/plus';
	import Send from '@lucide/svelte/icons/send';
	import { all, api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Workspace, WorkspaceLimits } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import OwnerDialog from '#lib/components/admin/OwnerDialog.svelte';
	import WorkspaceDialog from '#lib/components/admin/WorkspaceDialog.svelte';
	import WorkspaceInvites from '#lib/components/admin/WorkspaceInvites.svelte';
	import InviteDialog from '#lib/components/settings/InviteDialog.svelte';
	import type { InviteMode } from '#lib/api/types/settings.js';
	import WorkspacesTable from '#lib/components/admin/WorkspacesTable.svelte';
	import type { Transition } from '#lib/components/admin/status.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage } from '#lib/utils/errors.js';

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
	let inviteMode = $state<InviteMode>({ kind: 'new_workspace' });
	let inviteOpen = $state(false);
	let invitesReload = $state(0);
	let owning = $state<Workspace | null>(null);
	let ownerOpen = $state(false);
	let editing = $state<Workspace | null>(null);
	let pending = $state<{ w: Workspace; tr: Transition } | null>(null);
	let confirmOpen = $state(false);
	// The private-targets switch: the state to set, read from the limits route when asked.
	let privatePending = $state<{ w: Workspace; allow: boolean } | null>(null);
	let privateOpen = $state(false);
	let privateLoading = $state<string | null>(null);

	function handleCreate() {
		editing = null;
		formOpen = true;
	}
	function handleInvite(mode: InviteMode) {
		inviteMode = mode;
		inviteOpen = true;
	}
	function handleOwner(w: Workspace) {
		owning = w;
		ownerOpen = true;
	}
	function handleRename(w: Workspace) {
		editing = w;
		formOpen = true;
	}
	function handleTransition(w: Workspace, tr: Transition) {
		pending = { w, tr };
		confirmOpen = true;
	}
	async function handlePrivate(w: Workspace) {
		if (privateLoading) return;
		privateLoading = w.id;
		try {
			const limits = await api.get<WorkspaceLimits>(
				`/workspaces/${encodeURIComponent(w.id)}/limits`
			);
			privatePending = { w, allow: !limits.allow_private_targets };
			privateOpen = true;
		} catch (err) {
			toast.error(errorMessage(err, 'settings'));
		} finally {
			privateLoading = null;
		}
	}
	async function handlePrivateConfirm(token: string | undefined) {
		if (!privatePending) return;
		const { w, allow } = privatePending;
		await api.patch<WorkspaceLimits>(
			`/workspaces/${encodeURIComponent(w.id)}/limits`,
			{ allow_private_targets: allow },
			{ confirm: token }
		);
		toast.success(t(`admin.ws.done.private_${allow ? 'on' : 'off'}`, { name: w.name }));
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
	<PageHeader title={t('admin.ws.title')} subtitle={t('admin.ws.subtitle')}>
		{#snippet actions()}
			<Button variant="outline" onclick={() => handleInvite({ kind: 'new_workspace' })}>
				<Send />{t('admin.ws.invite_new')}
			</Button>
			<Button onclick={handleCreate}>
				<Plus />{t('admin.ws.create')}
			</Button>
		{/snippet}
	</PageHeader>

	{#if list.loading && !list.data}
		<Skeleton rows={5} height={44} />
	{:else if list.error && !list.data}
		<ErrorState error={list.error} scope="settings" onretry={list.refresh} />
	{:else if list.data && list.data.length === 0}
		<Card.Root>
			<EmptyState icon={Building} title={t('admin.ws.empty')} text={t('admin.ws.empty_text')}>
				{#snippet actions()}
					<Button onclick={handleCreate}>{t('admin.ws.create')}</Button>
				{/snippet}
			</EmptyState>
		</Card.Root>
	{:else if list.data}
		<Segmented class="mb-4" items={filters} bind:value={filter} />
		{#if items.length === 0}
			<Card.Root><EmptyState icon={Building} title={t('admin.ws.empty_filter')} /></Card.Root>
		{:else}
			<WorkspacesTable
				{items}
				onrename={handleRename}
				onprivate={handlePrivate}
				ontransition={handleTransition}
				onowner={handleOwner}
				onownership={(w: Workspace) => handleInvite({ kind: 'ownership', id: w.id, name: w.name })}
			/>
		{/if}
	{/if}

	<WorkspaceInvites reload={invitesReload} />
</div>

<InviteDialog
	bind:open={inviteOpen}
	mode={inviteMode}
	oncreated={() => {
		invitesReload++;
		void list.refresh();
	}}
/>
{#if owning}
	<OwnerDialog bind:open={ownerOpen} workspace={owning} onsaved={() => void list.refresh()} />
{/if}

<WorkspaceDialog bind:open={formOpen} workspace={editing} onsaved={() => void list.refresh()} />
{#if pending}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t(`admin.ws.confirm.${pending.tr}_title`, { name: pending.w.name })}
		description={t(`admin.ws.confirm.${pending.tr}_text`)}
		confirmLabel={t(`admin.ws.${pending.tr}`)}
		tone={pending.tr === 'delete' || pending.tr === 'suspend' ? 'danger' : 'success'}
		confirmAction={{ action: `workspace.${pending.tr}`, target: pending.w.id }}
		scope="settings"
		onconfirm={handleConfirm}
	/>
{/if}
{#if privatePending}
	{@const key = privatePending.allow ? 'private_on' : 'private_off'}
	<ConfirmDialog
		bind:open={privateOpen}
		title={t(`admin.ws.confirm.${key}_title`, { name: privatePending.w.name })}
		description={t(`admin.ws.confirm.${key}_text`)}
		confirmLabel={t(privatePending.allow ? 'admin.ws.private_allow' : 'admin.ws.private_block')}
		tone={privatePending.allow ? 'danger' : 'primary'}
		confirmAction={{ action: 'workspace.limits', target: privatePending.w.id }}
		scope="settings"
		onconfirm={handlePrivateConfirm}
	/>
{/if}

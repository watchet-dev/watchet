<script lang="ts">
	// Admin → Users (stage-0 spec, UI): list, invite admin, disable/enable, grant/revoke admin.
	import UserPlus from '@lucide/svelte/icons/user-plus';
	import { all, api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AdminUser } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import HubInvites from '#lib/components/admin/HubInvites.svelte';
	import UsersTable from '#lib/components/admin/UsersTable.svelte';
	import type { UserChange } from '#lib/components/admin/status.js';
	import Button from '#lib/components/settings/Button.svelte';
	import ConfirmDialog from '#lib/components/settings/ConfirmDialog.svelte';
	import ErrorCallout from '#lib/components/settings/ErrorCallout.svelte';
	import InviteDialog from '#lib/components/settings/InviteDialog.svelte';
	import PageHeader from '#lib/components/settings/PageHeader.svelte';
	import Skeleton from '#lib/components/settings/Skeleton.svelte';
	import { toast } from '#lib/components/settings/toast.svelte.js';

	const users = poll(() => all<AdminUser>('/users'), 30_000);
	$effect(() => users.start());

	let inviteOpen = $state(false);
	let invitesReload = $state(0);
	let pending = $state<{ u: AdminUser; change: UserChange } | null>(null);
	let confirmOpen = $state(false);

	const BODY = {
		disable: { disabled: true },
		enable: { disabled: false },
		grant: { is_admin: true },
		revoke: { is_admin: false }
	};

	function handleChange(u: AdminUser, change: UserChange) {
		pending = { u, change };
		confirmOpen = true;
	}

	async function handleConfirm(token: string | undefined) {
		if (!pending) return;
		const { u, change } = pending;
		await api.patch<AdminUser>(`/users/${encodeURIComponent(u.id)}`, BODY[change], {
			confirm: token
		});
		toast.success(t(`admin.users.done.${change}`, { name: u.name }));
		void users.refresh();
	}
</script>

<div class="max-w-[1440px]">
	<PageHeader title={t('admin.users.title')} description={t('admin.users.subtitle')}>
		{#snippet actions()}
			<Button variant="primary" onclick={() => (inviteOpen = true)}>
				<UserPlus class="size-3.5" />{t('admin.users.invite')}
			</Button>
		{/snippet}
	</PageHeader>

	{#if users.loading && !users.data}
		<Skeleton rows={4} />
	{:else if users.error && !users.data}
		<ErrorCallout error={users.error} onretry={users.refresh} />
	{:else if users.data}
		<UsersTable items={users.data} selfId={auth.me?.user.id ?? ''} onchange={handleChange} />
	{/if}

	<HubInvites reload={invitesReload} />
</div>

<InviteDialog bind:open={inviteOpen} oncreated={() => invitesReload++} />
{#if pending}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t(`admin.users.confirm.${pending.change}_title`, { name: pending.u.name })}
		description={t(`admin.users.confirm.${pending.change}_text`)}
		confirmLabel={t(`admin.users.${pending.change}`)}
		tone={pending.change === 'disable' || pending.change === 'revoke' ? 'danger' : 'primary'}
		confirmAction={{
			action:
				pending.change === 'disable' || pending.change === 'enable' ? 'user.status' : 'user.admin',
			target: pending.u.id
		}}
		onconfirm={handleConfirm}
	/>
{/if}

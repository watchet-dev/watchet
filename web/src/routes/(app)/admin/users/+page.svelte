<script lang="ts">
	// Admin → Users: list, disable/enable, grant/revoke admin, reset a regular user's two-factor
	// sign-in (S18-RST-1). Hub admins are never invited (D-13).
	import { all, api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AdminUser } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import UsersTable from '#lib/components/admin/UsersTable.svelte';
	import { userAction, type UserChange } from '#lib/components/admin/status.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import { toast } from '#lib/components/common/toast.js';

	const users = poll(() => all<AdminUser>('/users'), 30_000);
	$effect(() => users.start());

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
		const path = `/users/${encodeURIComponent(u.id)}`;
		if (change === 'totp_reset') await api.del(`${path}/totp`, { confirm: token });
		else await api.patch<AdminUser>(path, BODY[change], { confirm: token });
		toast.success(t(`admin.users.done.${change}`, { name: u.name }));
		void users.refresh();
	}
</script>

<div class="max-w-[90rem]">
	<PageHeader title={t('admin.users.title')} subtitle={t('admin.users.subtitle')} />

	{#if users.loading && !users.data}
		<Skeleton rows={4} height={44} />
	{:else if users.error && !users.data}
		<ErrorState error={users.error} scope="settings" onretry={users.refresh} />
	{:else if users.data}
		<UsersTable items={users.data} selfId={auth.me?.user.id ?? ''} onchange={handleChange} />
	{/if}
</div>

{#if pending}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t(`admin.users.confirm.${pending.change}_title`, { name: pending.u.name })}
		description={t(`admin.users.confirm.${pending.change}_text`)}
		confirmLabel={t(`admin.users.${pending.change}`)}
		tone={pending.change === 'enable' || pending.change === 'grant' ? 'primary' : 'danger'}
		confirmAction={{ action: userAction[pending.change], target: pending.u.id }}
		scope={pending.change === 'totp_reset' ? 'admin.users' : 'settings'}
		onconfirm={handleConfirm}
	/>
{/if}

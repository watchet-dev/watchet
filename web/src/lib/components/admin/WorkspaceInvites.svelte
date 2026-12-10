<script lang="ts">
	// Invites a hub admin issued (S6-INV-3, S6-ADM-4): new-workspace and ownership links, revocable.
	import { all, api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Invite } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import InviteTable from '#lib/components/settings/InviteTable.svelte';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import { toast } from '#lib/components/common/toast.js';

	type Props = { reload: number };
	let { reload }: Props = $props();

	const invites = poll(() => all<Invite>('/workspace-invites'), 30_000);
	$effect(() => invites.start());
	$effect(() => {
		if (reload) void invites.refresh();
	});

	let revoking = $state<Invite | null>(null);
	let open = $state(false);

	async function handleConfirm() {
		if (!revoking) return;
		await api.del(`/workspace-invites/${encodeURIComponent(revoking.id)}`);
		toast.success(t('settings.invites.revoked', { email: revoking.email }));
		void invites.refresh();
	}
</script>

{#if invites.loading && !invites.data}
	<Skeleton rows={2} height={44} />
{:else if invites.error && !invites.data}
	<ErrorState error={invites.error} scope="settings" onretry={invites.refresh} />
{:else if invites.data && invites.data.length > 0}
	<section class="mt-8">
		<h2 class="mb-3 text-base font-semibold tracking-[-0.01em]">{t('admin.ws.invites_pending')}</h2>
		<InviteTable
			invites={invites.data}
			showRole
			showWorkspace
			onrevoke={(inv: Invite) => {
				revoking = inv;
				open = true;
			}}
		/>
	</section>
{/if}

{#if revoking}
	<ConfirmDialog
		bind:open
		title={t('settings.invites.revoke_title')}
		description={t('settings.invites.revoke_text', { email: revoking.email })}
		confirmLabel={t('settings.invites.revoke')}
		scope="settings"
		onconfirm={handleConfirm}
	/>
{/if}

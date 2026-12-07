<script lang="ts">
	// Open invites of a workspace (routes 26-28): create a one-time link, list, revoke.
	import Mail from '@lucide/svelte/icons/mail';
	import Plus from '@lucide/svelte/icons/plus';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Invite } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from './Button.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Empty from './Empty.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import InviteDialog from './InviteDialog.svelte';
	import InviteTable from './InviteTable.svelte';
	import Skeleton from './Skeleton.svelte';
	import { card } from './table.js';
	import { toast } from './toast.svelte.js';

	type Props = { slug: string; wsId: string | null };
	let { slug, wsId }: Props = $props();

	const invites = poll(() => all<Invite>(ws(slug, '/invites')), 30_000);
	$effect(() => invites.start());

	let createOpen = $state(false);
	let revoking = $state<Invite | null>(null);
	let revokeOpen = $state(false);

	function handleRevoke(inv: Invite) {
		revoking = inv;
		revokeOpen = true;
	}

	async function handleConfirmRevoke() {
		if (!revoking) return;
		await api.del(ws(slug, `/invites/${encodeURIComponent(revoking.id)}`));
		toast.success(t('settings.invites.revoked', { email: revoking.email }));
		void invites.refresh();
	}
</script>

<div class="mb-4 flex items-center">
	<p class="text-[13px] text-text-secondary">{t('settings.invites.intro')}</p>
	<Button class="ml-auto" variant="primary" disabled={!wsId} onclick={() => (createOpen = true)}>
		<Plus class="size-3.5" />{t('settings.invites.create')}
	</Button>
</div>

{#if invites.loading && !invites.data}
	<Skeleton rows={3} />
{:else if invites.error && !invites.data}
	<ErrorCallout error={invites.error} onretry={invites.refresh} />
{:else if invites.data && invites.data.length === 0}
	<div class={card}>
		<Empty
			icon={Mail}
			title={t('settings.invites.empty')}
			text={t('settings.invites.empty_text')}
		/>
	</div>
{:else if invites.data}
	<InviteTable invites={invites.data} showRole onrevoke={handleRevoke} />
{/if}

{#if wsId}
	<InviteDialog
		bind:open={createOpen}
		workspace={{ slug, id: wsId }}
		oncreated={() => void invites.refresh()}
	/>
{/if}
{#if revoking}
	<ConfirmDialog
		bind:open={revokeOpen}
		title={t('settings.invites.revoke_title')}
		description={t('settings.invites.revoke_text', { email: revoking.email })}
		confirmLabel={t('settings.invites.revoke')}
		onconfirm={handleConfirmRevoke}
	/>
{/if}

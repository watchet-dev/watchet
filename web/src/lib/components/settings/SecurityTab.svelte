<script lang="ts">
	// Workspace security (owner only, S18-WS-1): require two-factor sign-in from everyone who opens
	// the workspace. The owner needs it on for themselves first; the hub refuses otherwise. Turning it off takes the password and the code.
	import { api, ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { card } from '#lib/components/common/styles.js';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { slug: string };
	let { slug }: Props = $props();

	const workspace = $derived(
		auth.me?.memberships.find((m) => m.workspace.slug === slug)?.workspace
	);
	const required = $derived(workspace?.totp_required ?? false);
	const mine = $derived(auth.me?.user.totp ?? false);
	let busy = $state(false);
	let confirmOpen = $state(false);

	async function save(value: boolean, token?: string) {
		await api.patch(ws(slug, '/settings'), { totp_required: value }, { confirm: token });
		await auth.load();
		toast.success(t(value ? 'settings.security.done_on' : 'settings.security.done_off'));
	}

	const handleOff = (token: string | undefined) => save(false, token);

	async function handleSwitch(value: boolean) {
		if (busy || value === required) return;
		if (!value) {
			confirmOpen = true;
			return;
		}
		busy = true;
		try {
			await save(true);
		} catch (e) {
			toast.error(errorMessage(e, 'settings'));
		} finally {
			busy = false;
		}
	}
</script>

<section class="{card} grid max-w-[47.5rem] gap-4 p-5">
	<div>
		<h2 class="text-base font-semibold">{t('settings.security.title')}</h2>
		<p class="mt-0.5 text-[0.8125rem] text-text-secondary">{t('settings.security.text')}</p>
	</div>
	<SwitchField
		bind:checked={() => required, (v: boolean) => void handleSwitch(v)}
		label={t('settings.security.require')}
		hint={t('settings.security.require_hint')}
		disabled={busy || (!mine && !required)}
	/>
	{#if !mine}
		<Callout tone="info">
			{t('settings.security.own_first')}
			{#snippet action()}
				<Button variant="outline" size="sm" href="/account">
					{t('settings.security.to_account')}
				</Button>
			{/snippet}
		</Callout>
	{/if}
</section>

{#if workspace}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t('settings.security.off_title')}
		description={t('settings.security.off_text')}
		confirmLabel={t('settings.security.off_confirm')}
		confirmAction={{ action: 'workspace.totp_off', target: workspace.id }}
		scope="settings"
		onconfirm={handleOff}
	/>
{/if}

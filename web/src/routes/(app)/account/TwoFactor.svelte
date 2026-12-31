<script lang="ts">
	// Two-factor sign-in (S18-UI-1): whether it is on, turning it on and off, new recovery codes.
	// Turning it on or off ends the other sessions, so `/me` is read again afterwards.
	import { api } from '#lib/api/http.js';
	import type { RecoveryCodes as Codes, TotpStatus } from '#lib/api/types/account.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate } from '#lib/utils/time.js';
	import RecoveryCodes from './RecoveryCodes.svelte';
	import Section from './Section.svelte';
	import TotpConfirm from './TotpConfirm.svelte';
	import TotpEnable from './TotpEnable.svelte';

	let status = $state<TotpStatus | null>(null);
	let error = $state<unknown>(null);
	let enabling = $state(false);
	let disabling = $state(false);
	let renewing = $state(false);
	let fresh = $state<string[] | null>(null);

	async function load() {
		error = null;
		try {
			status = await api.get<TotpStatus>('/account/totp');
		} catch (e) {
			error = e;
		}
	}
	$effect(() => void load());

	async function changed() {
		await Promise.all([load(), auth.load()]);
	}

	async function handleDisable(password: string, code: string) {
		await api.post<void>('/account/totp/disable', { password, code });
		await changed();
	}

	async function handleRenew(password: string, code: string) {
		const r = await api.post<Codes>('/account/totp/recovery-codes', { password, code });
		fresh = r.recovery_codes;
		await load();
	}
</script>

<Section title={t('account.totp.title')} text={t('account.totp.text')}>
	{#snippet actions()}
		{#if status?.enabled}
			<Button variant="outline" size="sm" onclick={() => (renewing = true)}>
				{t('account.totp.renew')}
			</Button>
			<Button variant="outline" size="sm" onclick={() => (disabling = true)}>
				{t('account.totp.disable')}
			</Button>
		{:else if status}
			<Button size="sm" onclick={() => (enabling = true)}>{t('account.totp.enable')}</Button>
		{/if}
	{/snippet}
	{#if error}
		<ErrorState {error} onretry={load} compact />
	{:else if !status}
		<Skeleton rows={1} height={20} />
	{:else if status.enabled}
		<div class="flex flex-wrap items-center gap-3 text-[0.8125rem] text-text-secondary">
			<StatusBadge tone="success">{t('account.totp.on')}</StatusBadge>
			{#if status.since_ms != null}
				<span>{t('account.totp.since', { date: formatDate(status.since_ms) })}</span>
			{/if}
			<span class={status.recovery_codes_left < 3 ? 'text-warning' : ''}>
				{tn('account.totp.left', status.recovery_codes_left, { n: status.recovery_codes_left })}
			</span>
		</div>
	{:else}
		<div class="flex items-center gap-3 text-[0.8125rem] text-text-secondary">
			<StatusBadge tone="neutral">{t('account.totp.off')}</StatusBadge>
			<span>{t('account.totp.off_text')}</span>
		</div>
	{/if}
</Section>

<TotpEnable bind:open={enabling} onenabled={() => void changed()} />
<TotpConfirm
	bind:open={disabling}
	title={t('account.totp.disable_title')}
	description={t('account.totp.disable_text')}
	confirmLabel={t('account.totp.disable')}
	danger
	recovery
	onconfirm={handleDisable}
/>
<TotpConfirm
	bind:open={renewing}
	title={t('account.totp.renew_title')}
	description={t('account.totp.renew_text')}
	confirmLabel={t('account.totp.renew')}
	onconfirm={handleRenew}
/>
{#if fresh}
	<Modal
		bind:open={
			() => fresh !== null,
			(v: boolean) => {
				if (!v) fresh = null;
			}
		}
		title={t('account.totp.renew_title')}
		held
	>
		<RecoveryCodes codes={fresh} />
		{#snippet footer()}
			<Button onclick={() => (fresh = null)}>{t('common.done')}</Button>
		{/snippet}
	</Modal>
{/if}

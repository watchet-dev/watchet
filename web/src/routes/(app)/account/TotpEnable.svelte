<script lang="ts">
	// Turning TOTP on (S18-ENR-1, S18-ENR-2): the password starts a setup, the QR code or the secret
	// goes into the authenticator app, a code from it turns TOTP on, and the recovery codes are shown
	// once. `onenabled` runs when the codes are dismissed: a failed `/me` before that would unmount the
	// page and take the only copy of the codes with it.
	import { ApiError, api } from '#lib/api/http.js';
	import type { RecoveryCodes as Codes, TotpSetup } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { isCodeError } from '#lib/components/common/twofactor.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import RecoveryCodes from './RecoveryCodes.svelte';

	type Props = { open: boolean; onenabled: () => void };
	let { open = $bindable(), onenabled }: Props = $props();

	const id = $props.id();
	let step = $state<'password' | 'scan' | 'codes'>('password');
	let password = $state('');
	let code = $state('');
	let setup = $state<TotpSetup | null>(null);
	let codes = $state<string[]>([]);
	let fieldError = $state<string>();
	let message = $state<string>();
	let busy = $state(false);

	// The hub sends a PNG data URL; anything else is not put into `src`.
	const qr = $derived(setup?.qr.startsWith('data:image/png;base64,') ? setup.qr : '');

	$effect(() => {
		if (open) {
			step = 'password';
			password = code = '';
			setup = null;
			codes = [];
			fieldError = message = undefined;
		}
	});

	async function start() {
		try {
			setup = await api.post<TotpSetup>('/account/totp/setup', { password });
			password = '';
			step = 'scan';
		} catch (e) {
			if (e instanceof ApiError && e.code === 'password_invalid')
				fieldError = errorMessage(e, 'account');
			else message = errorMessage(e, 'account');
		}
	}

	async function enable() {
		try {
			const r = await api.post<Codes>('/account/totp/enable', { code: code.trim() });
			codes = r.recovery_codes;
			step = 'codes';
		} catch (e) {
			if (e instanceof ApiError && e.code === 'totp_setup_expired') {
				step = 'password';
				setup = null;
				code = '';
				message = errorMessage(e, 'account');
			} else if (isCodeError(e)) fieldError = errorMessage(e, 'account');
			else message = errorMessage(e, 'account');
		}
	}

	function setOpen(value: boolean) {
		open = value;
		if (!value && step === 'codes') onenabled();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		fieldError = message = undefined;
		await (step === 'password' ? start() : enable());
		busy = false;
	}
</script>

<Modal
	bind:open={() => open, setOpen}
	title={t('account.totp.enable_title')}
	description={t(`account.totp.step_${step}`)}
	size={step === 'password' ? 'sm' : 'md'}
	{busy}
	held={step === 'codes'}
>
	{#if step === 'codes'}
		<RecoveryCodes {codes} />
	{:else}
		<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
			{#if step === 'password'}
				<PasswordField id="{id}-password" bind:value={password} error={fieldError} />
			{:else if setup}
				<div class="flex items-start gap-4">
					{#if qr}
						<img
							src={qr}
							alt={t('account.totp.qr_alt')}
							width="176"
							height="176"
							class="size-44 shrink-0 rounded-md bg-white [image-rendering:pixelated]"
						/>
					{/if}
					<div class="min-w-0 flex-1">
						<p class="text-[0.8125rem] text-text-secondary">{t('account.totp.secret')}</p>
						<CodeBlock code={setup.secret} class="mt-1.5" />
					</div>
				</div>
				<CodeField id="{id}-code" bind:value={code} error={fieldError} autofocus />
			{/if}
			{#if message}<Callout tone="danger">{message}</Callout>{/if}
		</form>
	{/if}
	{#snippet footer()}
		{#if step === 'codes'}
			<Button onclick={() => setOpen(false)}>{t('common.done')}</Button>
		{:else}
			<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>
				{t('common.cancel')}
			</Button>
			<Button
				type="submit"
				form="{id}-form"
				loading={busy}
				disabled={step === 'password' ? !password : !code.trim()}
			>
				{t(step === 'password' ? 'account.totp.continue' : 'account.totp.enable')}
			</Button>
		{/if}
	{/snippet}
</Modal>

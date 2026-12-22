<script lang="ts">
	// The code step of a sign-in with TOTP (S18-LOG-2, S18-LOG-3): an authenticator code or a
	// recovery code for the ticket of the password step. An invalid ticket (expired, used, too many
	// wrong codes) sends the user back to the password step. While authenticator codes are
	// refused after too many wrong ones, a recovery code still works (S18-LOG-5).
	import { ApiError } from '#lib/api/http.js';
	import type { LoginChallenge } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import { isAppCode } from '#lib/components/common/twofactor.js';
	import { card } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = {
		challenge: LoginChallenge;
		ondone: () => Promise<void>;
		/** Back to the password step, with a notice or none. */
		onrestart: (notice: string) => void;
	};
	let { challenge, ondone, onrestart }: Props = $props();

	let code = $state('');
	let busy = $state(false);
	let codeError = $state('');
	let error = $state('');
	let network = $state(false);
	let waitUntil = $state(0);
	let now = $state(Date.now());
	const wait = $derived(Math.max(0, Math.ceil((waitUntil - now) / 1000)));

	$effect(() => {
		if (waitUntil <= now) return;
		const id = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(id);
	});

	async function verify() {
		busy = true;
		codeError = error = '';
		network = false;
		try {
			await auth.loginCode(challenge.ticket, code.trim());
			await ondone();
		} catch (e) {
			if (e instanceof ApiError && e.code === 'totp_ticket_invalid') {
				onrestart(t('auth.login.code_expired'));
			} else if (e instanceof ApiError && e.code === 'totp_code_invalid') {
				codeError = t('auth.login.code_invalid');
			} else if (e instanceof ApiError && e.code === 'rate_limited') {
				now = Date.now();
				waitUntil = now + (e.retryAfter || 1) * 1000;
			} else {
				network = e instanceof ApiError && e.isNetwork;
				error = errorMessage(e);
			}
		} finally {
			busy = false;
		}
	}

	function submit(e: SubmitEvent) {
		e.preventDefault();
		void verify();
	}
</script>

<form class="{card} grid gap-4 p-6" onsubmit={submit}>
	<h1 class="text-lg font-semibold">{t('auth.login.code_title')}</h1>
	<p class="text-[0.8125rem] text-text-secondary">{t('auth.login.code_text')}</p>
	<CodeField id="code" bind:value={code} error={codeError || undefined} recovery autofocus />

	{#if wait > 0}
		<Callout tone="warning">{t('auth.login.code_wait', { s: wait })}</Callout>
	{:else if error}
		<Callout tone="danger">
			{error}
			{#snippet action()}
				{#if network}
					<Button variant="outline" size="sm" onclick={verify} disabled={busy}>
						{t('common.retry')}
					</Button>
				{/if}
			{/snippet}
		</Callout>
	{/if}

	<Button
		type="submit"
		size="lg"
		loading={busy}
		disabled={!code.trim() || (wait > 0 && isAppCode(code))}
	>
		{busy ? t('auth.login.verifying') : t('auth.login.verify')}
	</Button>
	<Button variant="ghost" onclick={() => onrestart('')} disabled={busy}>
		{t('auth.login.back')}
	</Button>
</form>

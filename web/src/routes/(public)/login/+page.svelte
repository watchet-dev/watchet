<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	// Sign in: errors inline, 429 countdown, network error + Retry,
	// success → `?next=` (same-origin path only) or `/`. No sign-up. An account with TOTP on gets the
	// code step next (S18-LOG-1).
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/http.js';
	import type { LoginChallenge } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { card } from '#lib/components/common/styles.js';
	import Wordmark from '#lib/components/layout/Wordmark.svelte';
	import { safeNext } from './next.js';
	import CodeStep from './CodeStep.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Input } from '#lib/components/ui/input/index.js';

	let email = $state('');
	let password = $state('');
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');
	let challenge = $state<LoginChallenge | null>(null);
	let network = $state(false);
	let waitUntil = $state(0);
	let now = $state(Date.now());

	const next = $derived(safeNext(page.url.searchParams.get('next'), location.origin));
	const wait = $derived(Math.max(0, Math.ceil((waitUntil - now) / 1000)));

	// Already signed in (e.g. the back button): go on.
	$effect(() => {
		if (!auth.ready) void auth.load();
		else if (auth.me) void goto(next, { replaceState: true });
	});

	$effect(() => {
		if (waitUntil <= now) return;
		const id = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(id);
	});

	async function signIn() {
		busy = true;
		error = notice = '';
		network = false;
		try {
			challenge = await auth.login(email.trim(), password);
			if (challenge) {
				password = '';
				return;
			}
			await goto(next, { replaceState: true });
		} catch (e) {
			if (e instanceof ApiError && e.code === 'invalid_credentials') {
				error = t('auth.login.invalid');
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
		void signIn();
	}
</script>

<svelte:head><title>{t('auth.login.title')} · Watchet</title></svelte:head>

<main class="grid min-h-screen place-items-center px-4">
	<div class="w-full max-w-[23.75rem]">
		<div class="mb-6 flex justify-center"><Wordmark class="text-[1.1875rem]" /></div>
		{#if challenge}
			<CodeStep
				{challenge}
				ondone={() => goto(next, { replaceState: true })}
				onrestart={(text: string) => {
					challenge = null;
					notice = text;
				}}
			/>
		{:else}
			<form class="{card} grid gap-4 p-6" onsubmit={submit}>
				<h1 class="text-lg font-semibold">{t('auth.login.title')}</h1>
				<Field id="email" label={t('auth.login.email')}>
					<Input
						id="email"
						type="email"
						autocomplete="username"
						required
						bind:value={email}
						aria-invalid={error && !network ? 'true' : undefined}
					/>
				</Field>
				<Field id="password" label={t('auth.login.password')}>
					<Input
						id="password"
						type="password"
						autocomplete="current-password"
						required
						bind:value={password}
						aria-invalid={error && !network ? 'true' : undefined}
					/>
				</Field>

				{#if wait > 0}
					<Callout tone="warning">{t('common.error.rate_limited', { s: wait })}</Callout>
				{:else if notice}
					<Callout tone="warning">{notice}</Callout>
				{:else if error}
					<Callout tone="danger">
						{error}
						{#snippet action()}
							{#if network}
								<Button variant="outline" size="sm" onclick={signIn} disabled={busy}>
									{t('common.retry')}
								</Button>
							{/if}
						{/snippet}
					</Callout>
				{/if}

				<Button type="submit" size="lg" loading={busy} disabled={wait > 0 || !email || !password}>
					{busy ? t('auth.login.submitting') : t('auth.login.submit')}
				</Button>
			</form>
		{/if}
		<p class="mt-4 text-center text-xs text-text-muted">{t('auth.login.no_account')}</p>
	</div>
</main>

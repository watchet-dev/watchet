<script lang="ts">
	// Accept an invite (S0-INV-4…6, S6-INV-3). Shows what the
	// link grants; signed out → create the account with the invited email; signed in with that email
	// → Join; signed in as someone else → sign out first. A new-workspace invite also asks for the
	// workspace name and slug. Success → the workspace (or `/`).
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError, api } from '#lib/api/http.js';
	import type { JoinAccept, JoinView, Me } from '#lib/api/types/core.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { card } from '#lib/components/common/styles.js';
	import Wordmark from '#lib/components/layout/Wordmark.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import SignupForm from './SignupForm.svelte';
	import WorkspaceFields from './WorkspaceFields.svelte';
	import { forgetToken, readToken } from './token.js';
	import { landingSlug } from './landing.js';

	const token = readToken(location.hash);
	const signIn = '/login?next=%2Finvite';

	let view = $state<JoinView | null>(null);
	let invalid = $state(!token);
	let loadError = $state<unknown>(null);
	let busy = $state(false);
	let error = $state('');
	let exists = $state(false);
	let wsName = $state('');
	let wsSlug = $state('');
	let wsErrors = $state<Record<string, string>>({});

	const mismatch = $derived(
		!!view && !!auth.me && auth.me.user.email.toLowerCase() !== view.email.toLowerCase()
	);
	const role = $derived(t(`shell.role.${view?.role}`));
	const isNew = $derived(view?.kind === 'new_workspace');
	const intro = $derived.by(() => {
		if (!view) return '';
		const inviter = view.inviter.name;
		if (view.kind === 'new_workspace') return t('auth.invite.to_new', { inviter });
		const name = view.workspace?.name ?? '';
		if (view.kind === 'ownership') return t('auth.invite.to_owner', { inviter, name });
		return t('auth.invite.to_workspace', { inviter, name, role });
	});

	async function load() {
		loadError = null;
		try {
			view = await api.post<JoinView>('/join/view', { token });
		} catch (e) {
			if (e instanceof ApiError && (e.status === 404 || e.status === 410)) {
				invalid = true;
				forgetToken();
			} else loadError = e;
		}
	}

	async function retry() {
		await Promise.all([loadError ? load() : null, auth.ready ? null : auth.load()]);
	}

	async function signOut() {
		error = '';
		try {
			await auth.logout('/invite');
		} catch (e) {
			error = errorMessage(e);
		}
	}

	$effect(() => {
		if (!auth.ready) void auth.load();
	});
	if (token) void load();
	// The token is kept for this tab (token.ts); drop it from the address bar and history.
	onMount(() => {
		if (location.hash)
			void goto(location.pathname + location.search, {
				state: page.state,
				shallow: true,
				replace: true
			});
	});

	async function done(before: Me['memberships']) {
		forgetToken();
		const slug = isNew
			? landingSlug(before, auth.me?.memberships ?? [], wsSlug.trim())
			: view?.workspace?.slug;
		await goto(slug ? `/w/${encodeURIComponent(slug)}` : '/', { replace: true });
	}

	/** Accepts; answers with field errors for the signup form, everything else lands in `error`. */
	async function accept(extra: Partial<JoinAccept> = {}): Promise<Record<string, string>> {
		busy = true;
		error = '';
		exists = false;
		wsErrors = {};
		const workspace = isNew
			? {
					workspace_name: wsName.trim(),
					...(wsSlug.trim() ? { workspace_slug: wsSlug.trim() } : {})
				}
			: {};
		const before = auth.me?.memberships ?? [];
		try {
			await auth.join({ token, ...workspace, ...extra });
			await done(before);
			return {};
		} catch (e) {
			const code = e instanceof ApiError ? e.code : '';
			if (code === 'already_member') await done(before);
			else if (code === 'invite_invalid') invalid = true;
			else if (code === 'account_exists') exists = true;
			else {
				const fields = fieldErrors(e, 'auth');
				const rest: Record<string, string> = {};
				for (const [k, v] of Object.entries(fields)) {
					if (k.startsWith('workspace_')) wsErrors[k] = v;
					else rest[k] = v;
				}
				if (Object.keys(fields).length) return rest;
				error = errorMessage(e, 'auth');
			}
			return {};
		} finally {
			busy = false;
		}
	}

	const signup = (name: string, password: string) =>
		accept({
			name,
			password,
			lang: i18n.lang,
			tz: Intl.DateTimeFormat().resolvedOptions().timeZone
		});
</script>

<svelte:head><title>{t('auth.invite.title')} · Watchet</title></svelte:head>

<main class="grid min-h-screen place-items-center px-4 py-8">
	<div class="w-full max-w-[26.25rem]">
		<div class="mb-6 flex justify-center"><Wordmark class="text-[1.1875rem]" /></div>
		<div class="{card} grid gap-4 p-6">
			<h1 class="text-lg font-semibold">{t('auth.invite.title')}</h1>

			{#if invalid}
				<p class="text-sm text-text-secondary">
					{t(token ? 'auth.invite.invalid' : 'auth.invite.missing')}
				</p>
				<Button href="/" variant="outline">{t('auth.invite.home')}</Button>
			{:else if loadError || (auth.error && !auth.ready)}
				<ErrorState error={loadError ?? auth.error} onretry={retry} />
			{:else if !view || !auth.ready}
				<Skeleton rows={3} />
			{:else}
				<p class="text-sm text-text-secondary">{intro}</p>
				<p class="text-xs text-text-tertiary">
					{t('auth.invite.for', { email: view.email, date: formatDateTime(view.expires_ms) })}
				</p>

				{#if exists}
					<Callout tone="warning">
						{t('auth.invite.exists')}
						{#snippet action()}
							<Button href={signIn} variant="outline" size="sm">{t('auth.login.submit')}</Button>
						{/snippet}
					</Callout>
				{:else if error}
					<Callout tone="danger">{error}</Callout>
				{/if}

				{#if isNew && !mismatch}
					<WorkspaceFields bind:name={wsName} bind:slug={wsSlug} errors={wsErrors} />
				{/if}

				{#if !auth.me}
					<SignupForm email={view.email} {busy} onsubmit={signup} />
					<p class="text-center text-xs text-text-muted">
						{t('auth.invite.have_account')}
						<a class="underline" href={signIn}>{t('auth.login.submit')}</a>
					</p>
				{:else if mismatch}
					<Callout tone="warning">
						{t('auth.invite.mismatch', { email: view.email, me: auth.me.user.email })}
					</Callout>
					<Button variant="outline" onclick={signOut}>
						{t('auth.invite.sign_out')}
					</Button>
				{:else}
					<Button size="lg" loading={busy} onclick={() => accept()}>
						{t('auth.invite.join')}
					</Button>
				{/if}
			{/if}
		</div>
	</div>
</main>

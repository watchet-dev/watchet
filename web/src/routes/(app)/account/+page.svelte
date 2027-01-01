<script lang="ts">
	// Account: Profile, Password, Two-factor sign-in, Sessions, API tokens, Appearance. Dark only, so no theme.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { ApiTokenList } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { isExpired } from '#lib/components/settings/tokens.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Profile from './Profile.svelte';
	import Password from './Password.svelte';
	import TwoFactor from './TwoFactor.svelte';
	import Sessions from './Sessions.svelte';
	import Tokens from './Tokens.svelte';
	import Appearance from './Appearance.svelte';

	const tokens = poll((signal) => api.get<ApiTokenList>('/account/tokens', { signal }), 30_000);
	$effect(() => tokens.start());
	/** null when the list could not be read: it may hold tokens. */
	const working = $derived(
		tokens.data?.items.filter((x) => !isExpired(x)).length ?? (tokens.error ? null : 0)
	);
</script>

<PageHeader title={t('account.title')} subtitle={t('account.subtitle')} />

<div class="grid max-w-[47.5rem] gap-5">
	<Profile />
	<Password tokens={working} />
	<TwoFactor />
	<Sessions tokens={working} />
	<Tokens {tokens} />
	<Appearance />
</div>

<script lang="ts">
	// The user's API tokens in all their workspaces (S26-UI-1): list, create, revoke.
	import Plus from '@lucide/svelte/icons/plus';
	import { api } from '#lib/api/http.js';
	import type { Resource } from '#lib/api/poll.svelte.js';
	import type { ApiToken, ApiTokenList } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import TokenList from '#lib/components/settings/TokenList.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import Section from './Section.svelte';
	import TokenDialog from './TokenDialog.svelte';

	type Props = { tokens: Resource<ApiTokenList> };
	let { tokens }: Props = $props();

	let createOpen = $state(false);
	const memberships = $derived(auth.me?.memberships ?? []);

	async function revoke(token: ApiToken) {
		await api.del(`/account/tokens/${encodeURIComponent(token.id)}`);
		void tokens.refresh();
	}
</script>

<Section title={t('account.tokens.title')} text={t('account.tokens.text')}>
	{#snippet actions()}
		<Button disabled={memberships.length === 0} onclick={() => (createOpen = true)}>
			<Plus />{t('account.tokens.create')}
		</Button>
	{/snippet}

	{#if tokens.loading && !tokens.data}
		<Skeleton rows={2} height={64} label={t('common.loading')} />
	{:else if tokens.error && !tokens.data}
		<ErrorState error={tokens.error} onretry={tokens.refresh} />
	{:else if tokens.data && tokens.data.items.length === 0}
		<p class="text-[0.8125rem] text-text-tertiary">
			{t(memberships.length ? 'account.tokens.empty' : 'account.tokens.no_workspace')}
		</p>
	{:else if tokens.data}
		<TokenList tokens={tokens.data.items} {revoke} />
	{/if}
</Section>

{#if memberships.length}
	<TokenDialog bind:open={createOpen} {memberships} oncreated={() => void tokens.refresh()} />
{/if}

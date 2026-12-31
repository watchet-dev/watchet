<script lang="ts">
	// The API tokens of all members, for the owner of the workspace (S26-OWN-1). Members make theirs
	// in their account.
	import KeyRound from '@lucide/svelte/icons/key-round';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { ApiToken, ApiTokenList } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import TokenList from './TokenList.svelte';

	type Props = { slug: string };
	let { slug }: Props = $props();

	const tokens = poll((signal) => api.get<ApiTokenList>(ws(slug, '/tokens'), { signal }), 30_000);
	$effect(() => tokens.start());

	async function revoke(token: ApiToken) {
		await api.del(ws(slug, `/tokens/${encodeURIComponent(token.id)}`));
		void tokens.refresh();
	}
</script>

<div class="mb-4 flex items-center gap-4">
	<p class="text-[0.8125rem] text-text-secondary">{t('settings.tokens.intro')}</p>
	<Button class="ml-auto" variant="outline" href="/account">
		{t('settings.tokens.to_account')}
	</Button>
</div>

{#if tokens.loading && !tokens.data}
	<Skeleton rows={3} height={64} label={t('common.loading')} />
{:else if tokens.error && !tokens.data}
	<ErrorState error={tokens.error} scope="settings" onretry={tokens.refresh} />
{:else if tokens.data && tokens.data.items.length === 0}
	<Card.Root>
		<EmptyState
			icon={KeyRound}
			title={t('settings.tokens.empty')}
			text={t('settings.tokens.empty_text')}
		/>
	</Card.Root>
{:else if tokens.data}
	<TokenList tokens={tokens.data.items} showOwner {revoke} />
{/if}

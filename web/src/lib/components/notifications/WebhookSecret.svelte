<script lang="ts">
	// The webhook's signing secret (S15-WH-2, S15-UI-2): before the first save a note that the hub
	// creates one; right after a create or a replace the secret in full with a copy button, shown
	// once; otherwise the masked secret and New secret, confirmed inline since the old one stops
	// working at once.
	import KeyRound from '@lucide/svelte/icons/key-round';
	import { api } from '#lib/api/http.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { alertsPath } from './scope.js';

	type Props = {
		slug: string | null;
		/** null before the first save. */
		channel: Channel | null;
		/** The secret in full from the last create or replace, '' otherwise. */
		secret: string;
		pending?: boolean;
		onreplaced: (c: Channel) => void;
	};
	let { slug, channel, secret, pending = $bindable(false), onreplaced }: Props = $props();

	let confirming = $state(false);
	let error = $state('');
	const masked = $derived(channel?.type === 'webhook' ? (channel.config.secret ?? '') : '');

	async function handleReplace() {
		if (!channel) return;
		pending = true;
		error = '';
		try {
			const c = await api.patch<Channel>(alertsPath(slug, `/channels/${channel.id}`), {
				new_secret: true
			});
			confirming = false;
			onreplaced(c);
		} catch (e) {
			error = errorMessage(e, 'notifications');
		} finally {
			pending = false;
		}
	}
</script>

<div class="mt-4 space-y-2">
	<p class="flex items-center gap-1.5 text-[0.8125rem] font-medium text-text-secondary">
		<KeyRound class="size-4" />{t('notifications.secret.title')}
	</p>
	{#if !channel}
		<p class="text-xs text-text-tertiary">{t('notifications.secret.later')}</p>
	{:else if secret}
		<Callout tone="warning">
			{t('notifications.secret.once')}
			<span class="mt-2 flex items-center gap-2">
				<code class="min-w-0 font-mono text-xs break-all">{secret}</code>
				<CopyButton text={secret} />
			</span>
		</Callout>
	{:else}
		<div class="flex flex-wrap items-center gap-3">
			<span class="font-mono text-xs text-text-secondary">
				{t('notifications.secret.masked', { masked })}
			</span>
			{#if !confirming}
				<Button variant="outline" size="sm" onclick={() => (confirming = true)}>
					{t('notifications.secret.new')}
				</Button>
			{/if}
		</div>
	{/if}
	{#if confirming && !secret}
		<Callout tone="warning">
			{t('notifications.secret.confirm')}
			<span class="mt-2 flex gap-2">
				<Button size="sm" variant="destructive" loading={pending} onclick={handleReplace}>
					{t('notifications.secret.replace')}
				</Button>
				<Button size="sm" variant="ghost" onclick={() => (confirming = false)}>
					{t('common.cancel')}
				</Button>
			</span>
		</Callout>
	{/if}
	{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
</div>

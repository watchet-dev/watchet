<script lang="ts">
	// Connects a chat through the hub's own bot (S9-UI-1): the channel's settings, a private chat
	// or a group, then a t.me link to open. The form polls the link until a chat is connected,
	// then hands the new channel to the dialog; an expired or failed link offers a new one.
	import { api } from '#lib/api/http.js';
	import type { Channel, TelegramLink } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import type { Tone } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatTime } from '#lib/utils/time.js';
	import {
		channelErrors,
		linkBody,
		linkNotice,
		telegramURL,
		type ChannelDraft,
		type ChannelErrors
	} from './channel.js';
	import ChannelFields from './ChannelFields.svelte';
	import { alertsPath } from './scope.js';

	type Props = {
		slug: string | null;
		bot: string;
		draft: ChannelDraft;
		onconnected: (c: Channel) => void;
	};
	let { slug, bot, draft = $bindable(), onconnected }: Props = $props();

	let kind = $state<'private' | 'group'>('private');
	let link = $state<TelegramLink | null>(null);
	let url = $state<string | undefined>();
	let fieldErrors = $state<ChannelErrors>({});
	// The failed request itself, so its message follows a language switch.
	let failure = $state<unknown>(null);
	const errors = $derived<ChannelErrors>(
		failure ? { ...fieldErrors, form: errorMessage(failure, 'notifications') } : fieldErrors
	);
	let pending = $state(false);
	let refreshing = false;
	const linkTone: Record<TelegramLink['state'], Tone> = {
		waiting: 'info',
		connected: 'success',
		expired: 'warning',
		failed: 'warning'
	};

	async function handleCreate(e: SubmitEvent) {
		e.preventDefault();
		pending = true;
		fieldErrors = {};
		failure = null;
		try {
			const l = await api.post<TelegramLink>(
				alertsPath(slug, '/telegram-links'),
				linkBody(draft, kind === 'group')
			);
			link = l;
			url = telegramURL(l.url);
		} catch (err) {
			const { form, ...fields } = channelErrors(err);
			fieldErrors = fields;
			if (form) failure = err;
		} finally {
			pending = false;
		}
	}

	// One request at a time; a connected link stops the polling before the channel is fetched once.
	async function refresh(id: string) {
		if (refreshing) return;
		refreshing = true;
		try {
			const l = await api.get<TelegramLink>(alertsPath(slug, `/telegram-links/${id}`));
			link = l;
			if (l.state === 'connected' && l.channel_id) {
				onconnected(await api.get<Channel>(alertsPath(slug, `/channels/${l.channel_id}`)));
			}
		} catch (err) {
			failure = err;
		} finally {
			refreshing = false;
		}
	}

	$effect(() => {
		if (link?.state !== 'waiting') return;
		const id = link.id;
		const timer = setInterval(() => void refresh(id), 2000);
		return () => clearInterval(timer);
	});
</script>

{#if !link}
	<form id="link-form" class="space-y-4" onsubmit={handleCreate} novalidate>
		<p class="text-[0.8125rem] font-medium text-text-secondary">
			{t('notifications.field.chat_kind')}
		</p>
		<Segmented
			label={t('notifications.field.chat_kind')}
			items={[
				{ id: 'private', label: t('notifications.field.chat_private') },
				{ id: 'group', label: t('notifications.field.chat_group') }
			]}
			bind:value={() => kind, (v: string) => (kind = v === 'group' ? 'group' : 'private')}
		/>
		<ChannelFields bind:draft {errors} variant="link" editing={false} />
		<Button type="submit" loading={pending}>{t('notifications.link.create')}</Button>
	</form>
{:else}
	<div class="space-y-4" role="status">
		<Callout tone={linkTone[link.state]}>{t(linkNotice(link))}</Callout>
		{#if link.state === 'waiting' && url}
			<div class="flex flex-wrap items-center gap-2">
				<Button href={url} target="_blank" rel="noopener noreferrer">
					{t('notifications.link.open', { bot })}
				</Button>
				<CopyButton text={url} label={t('notifications.link.copy')} />
			</div>
			<p class="text-xs text-text-tertiary">
				{t('notifications.link.expires', { time: formatTime(link.expires_ms) })}
			</p>
		{:else}
			<Button
				variant="outline"
				onclick={() => {
					link = null;
					failure = null;
				}}
			>
				{t('notifications.link.again')}
			</Button>
		{/if}
		{#if errors.form}<p class="text-[0.8125rem] text-danger">{errors.form}</p>{/if}
	</div>
{/if}

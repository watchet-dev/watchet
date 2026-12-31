<script lang="ts">
	// Add channel: the type (S9-UI-1, S15-UI-1), then the hub bot's link form or the type's fields.
	// Edit: the same fields; tokens are never shown, a hub bot chat cannot be changed (S9-UI-2). A
	// webhook's secret is shown once, after a create and after New secret (S15-UI-2). After a create
	// or a connected chat the dialog stays open on the channel so a test can be sent.
	import { untrack } from 'svelte';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import { api } from '#lib/api/http.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import {
		channelErrors,
		createBody,
		draftOf,
		emptyDraft,
		freshSecret,
		isHubBot,
		patchBody,
		withType,
		type ChannelChoice,
		type ChannelErrors
	} from './channel.js';
	import ChannelFields from './ChannelFields.svelte';
	import ChannelTypes from './ChannelTypes.svelte';
	import HubBotConnect from './HubBotConnect.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { alertsPath } from './scope.js';
	import TestSend from './TestSend.svelte';
	import WebhookSecret from './WebhookSecret.svelte';

	type Props = {
		open: boolean;
		/** null: the hub's own channels. */
		slug: string | null;
		channel: Channel | null;
		onsaved: (c: Channel) => void;
		/** A test was sent, so the channel has a new status. */
		ontested: () => void;
	};
	let { open = $bindable(), slug, channel, onsaved, ontested }: Props = $props();

	let current = $state<Channel | null>(null);
	let step = $state<'type' | 'link' | 'form'>('type');
	let draft = $state(emptyDraft('en', 'UTC'));
	// The draft as the form showed it last: when it opened, after a type was picked, after a save.
	let initial = $state.raw(emptyDraft('en', 'UTC'));
	const dirty = $derived(changed(initial, draft));
	let errors = $state<ChannelErrors>({});
	let pending = $state(false);
	/** A new webhook secret is on its way; it is shown only once. */
	let replacing = $state(false);
	let saved = $state<'' | 'saved' | 'connected'>('');
	let bot = $state('');
	let secret = $state('');
	let ridOf = requestIds();

	$effect(() => {
		if (!open) return;
		untrack(() => {
			const user = auth.me?.user;
			current = channel;
			step = channel ? 'form' : 'type';
			draft = channel ? draftOf(channel) : emptyDraft(user?.lang ?? 'en', user?.tz ?? 'UTC');
			initial = $state.snapshot(draft);
			errors = {};
			saved = '';
			secret = '';
			ridOf = requestIds();
		});
	});

	function handlePick(choice: ChannelChoice) {
		if (choice === 'hub_bot') {
			step = 'link';
			return;
		}
		draft = withType(draft, choice);
		initial = $state.snapshot(draft);
		step = 'form';
	}

	function show(c: Channel, how: 'saved' | 'connected') {
		current = c;
		draft = draftOf(c);
		initial = $state.snapshot(draft);
		step = 'form';
		saved = how;
		secret = freshSecret(c) || secret;
		onsaved(c);
	}

	async function handleSave(e: SubmitEvent) {
		e.preventDefault();
		pending = true;
		errors = {};
		saved = '';
		try {
			const body = createBody(draft);
			const c = current
				? await api.patch<Channel>(
						alertsPath(slug, `/channels/${current.id}`),
						patchBody(current, draft)
					)
				: await api.post<Channel>(alertsPath(slug, '/channels'), { ...body, rid: ridOf(body) });
			show(c, 'saved');
		} catch (err) {
			errors = channelErrors(err, draft.type);
		} finally {
			pending = false;
		}
	}
</script>

<Modal
	bind:open
	size="lg"
	title={current ? t('notifications.channel.edit') : t('notifications.channel.add')}
	description={step === 'type' ? t('notifications.channel.pick_type') : undefined}
	{dirty}
	busy={pending || replacing}
	held={!!secret}
>
	{#if step === 'type'}
		<ChannelTypes bind:bot onpick={handlePick} />
	{:else if step === 'link'}
		<HubBotConnect {slug} {bot} bind:draft onconnected={(c: Channel) => show(c, 'connected')} />
	{:else}
		<form id="channel-form" onsubmit={handleSave} novalidate>
			<ChannelFields
				bind:draft
				{errors}
				variant={isHubBot(current) ? 'hub_bot' : 'own'}
				channel={current}
			/>
		</form>
		{#if draft.type === 'webhook'}
			<WebhookSecret
				{slug}
				channel={current}
				{secret}
				bind:pending={replacing}
				onreplaced={(c: Channel) => show(c, 'saved')}
			/>
		{/if}
		{#if saved}
			<p class="mt-4 flex items-center gap-1.5 text-[0.8125rem] text-success" role="status">
				<CircleCheck class="size-4" />{saved === 'connected'
					? t('notifications.link.connected')
					: t('notifications.channel.saved')}
			</p>
		{/if}
	{/if}
	{#snippet footer(close)}
		{#if step === 'form'}
			{#if current}
				<span class="mr-auto min-w-0">
					<TestSend {slug} channelId={current.id} size="default" {ontested} />
				</span>
			{/if}
			<Button variant="ghost" disabled={pending || replacing} onclick={close}>
				{saved ? t('notifications.done') : t('common.cancel')}
			</Button>
			<Button variant="default" size="lg" type="submit" form="channel-form" loading={pending}>
				{t('common.save')}
			</Button>
		{:else if step === 'link'}
			<Button variant="ghost" onclick={close}>{t('common.cancel')}</Button>
		{/if}
	{/snippet}
</Modal>

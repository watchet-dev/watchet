<script lang="ts">
	import { cn } from '#lib/utils.js';
	import { toneTile } from '#lib/components/common/styles.js';
	// Add channel: type cards, then the type's fields. Edit: the same fields; the token is never shown.
	// After a create the dialog stays open on the saved channel so a test can be sent (saving needs no test).
	import { untrack } from 'svelte';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import Send from '@lucide/svelte/icons/send';
	import { api } from '#lib/api/http.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import {
		channelErrors,
		createBody,
		draftOf,
		emptyDraft,
		patchBody,
		type ChannelErrors
	} from './channel.js';
	import ChannelFields from './ChannelFields.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { alertsPath } from './scope.js';
	import TestSend from './TestSend.svelte';

	type Props = {
		open: boolean;
		/** null: the hub's own channels. */
		slug: string | null;
		channel: Channel | null;
		onsaved: (c: Channel) => void;
	};
	let { open = $bindable(), slug, channel, onsaved }: Props = $props();

	let current = $state<Channel | null>(null);
	let step = $state<'type' | 'form'>('type');
	let draft = $state(emptyDraft());
	let errors = $state<ChannelErrors>({});
	let pending = $state(false);
	let saved = $state(false);

	$effect(() => {
		if (!open) return;
		untrack(() => {
			current = channel;
			step = channel ? 'form' : 'type';
			draft = channel ? draftOf(channel) : emptyDraft();
			errors = {};
			saved = false;
		});
	});

	async function handleSave(e: SubmitEvent) {
		e.preventDefault();
		pending = true;
		errors = {};
		saved = false;
		try {
			const c = current
				? await api.patch<Channel>(
						alertsPath(slug, `/channels/${current.id}`),
						patchBody(current, draft)
					)
				: await api.post<Channel>(alertsPath(slug, '/channels'), createBody(draft));
			current = c;
			draft = draftOf(c);
			saved = true;
			onsaved(c);
		} catch (err) {
			errors = channelErrors(err);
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
>
	{#if step === 'type'}
		<Button
			variant="outline"
			onclick={() => (step = 'form')}
			class="h-auto w-full justify-start gap-4 p-4 text-left font-normal"
		>
			<span class={cn('flex size-10 items-center justify-center rounded-lg', toneTile('info'))}>
				<Send class="size-5" />
			</span>
			<span>
				<span class="block text-sm font-medium">{t('notifications.type.telegram')}</span>
				<span class="block text-[0.8125rem] text-text-secondary">
					{t('notifications.type.telegram_text')}
				</span>
			</span>
		</Button>
	{:else}
		<form id="channel-form" onsubmit={handleSave} novalidate>
			<ChannelFields bind:draft {errors} editing={!!current} masked={current?.config.bot_token} />
		</form>
		{#if saved}
			<p class="mt-4 flex items-center gap-1.5 text-[0.8125rem] text-success" role="status">
				<CircleCheck class="size-4" />{t('notifications.channel.saved')}
			</p>
		{/if}
	{/if}
	{#snippet footer()}
		{#if step === 'form'}
			{#if current}
				<span class="mr-auto min-w-0">
					<TestSend {slug} channelId={current.id} size="default" />
				</span>
			{/if}
			<Button variant="ghost" onclick={() => (open = false)}>
				{saved ? t('notifications.done') : t('common.cancel')}
			</Button>
			<Button variant="default" size="lg" type="submit" form="channel-form" loading={pending}>
				{t('common.save')}
			</Button>
		{/if}
	{/snippet}
</Modal>

<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	// Channel fields: name; the own bot's token and chat ID (S1-TG-1) or the chat of the hub's bot
	// (S9-UI-2); the webhook, ntfy or email fields (S15-UI-2); the chat webhook or Pushover fields
	// (S16-UI-1); language and time zone (S9-CH-1);
	// enabled and default flags. `link` is the form of a chat not connected yet: its name may stay
	// empty.
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { chatHost, isChat, type ChannelDraft, type ChannelErrors } from './channel.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import ChatFields from './ChatFields.svelte';
	import EmailFields from './EmailFields.svelte';
	import LocaleFields from './LocaleFields.svelte';
	import NtfyFields from './NtfyFields.svelte';
	import PushoverFields from './PushoverFields.svelte';
	import WebhookFields from './WebhookFields.svelte';

	type Props = {
		draft: ChannelDraft;
		errors: ChannelErrors;
		/** How a Telegram channel connects; the other types ignore it. */
		variant: 'own' | 'hub_bot' | 'link';
		/** The saved channel; null or undefined while adding. */
		channel?: Channel | null;
	};
	let { draft = $bindable(), errors, variant, channel }: Props = $props();

	const editing = $derived(!!channel);
	const telegram = $derived(channel?.type === 'telegram' ? channel.config : undefined);
	const masked = $derived(telegram?.bot_token);
	const chatTitle = $derived(telegram?.chat_title);
</script>

<div class="space-y-4">
	{#if errors.form}
		<Callout tone="danger">{errors.form}</Callout>
	{/if}
	<Field
		id="ch-name"
		label={t('notifications.field.name')}
		help={variant === 'link' ? t('notifications.field.name_auto') : undefined}
		optional={variant === 'link'}
		error={errors.name}
	>
		<Input
			id="ch-name"
			bind:value={draft.name}
			required={variant !== 'link'}
			maxlength={100}
			placeholder={t('notifications.field.name_ph')}
			aria-invalid={!!errors.name}
		/>
	</Field>
	{#if draft.type === 'webhook'}
		<WebhookFields bind:draft {errors} />
	{:else if draft.type === 'ntfy'}
		<NtfyFields
			bind:draft
			{errors}
			masked={channel?.type === 'ntfy' ? channel.config.token : undefined}
		/>
	{:else if draft.type === 'email'}
		<EmailFields bind:draft {errors} />
	{:else if isChat(draft.type)}
		<ChatFields bind:draft {errors} type={draft.type} {editing} host={chatHost(channel)} />
	{:else if draft.type === 'pushover'}
		<PushoverFields
			bind:draft
			{errors}
			stored={channel?.type === 'pushover' ? channel.config : undefined}
		/>
	{:else if variant === 'own'}
		<Field
			id="ch-token"
			label={t('notifications.field.token')}
			help={editing
				? t('notifications.field.token_keep', { masked: masked ?? '' })
				: t('notifications.field.token_help')}
			error={errors.bot_token}
		>
			<Input
				id="ch-token"
				class="font-mono"
				type="password"
				autocomplete="off"
				bind:value={draft.bot_token}
				required={!editing}
				placeholder={editing ? masked : '123456:ABC…'}
				aria-invalid={!!errors.bot_token}
			/>
		</Field>
		<Field
			id="ch-chat"
			label={t('notifications.field.chat')}
			help={t('notifications.field.chat_help')}
			error={errors.chat_id}
		>
			<Input
				id="ch-chat"
				class="font-mono"
				bind:value={draft.chat_id}
				required
				placeholder="-1001234567890"
				aria-invalid={!!errors.chat_id}
			/>
		</Field>
	{:else if variant === 'hub_bot'}
		<Field
			id="ch-hub-chat"
			label={t('notifications.field.hub_chat')}
			help={t('notifications.field.hub_chat_help')}
		>
			<Input id="ch-hub-chat" value={chatTitle ?? ''} readonly disabled />
		</Field>
	{/if}
	<LocaleFields bind:draft {errors} />
	<div class="flex items-center gap-8 pt-1">
		<label class="flex items-center gap-2.5 text-[0.8125rem]">
			<Switch bind:checked={draft.enabled} aria-label={t('notifications.field.enabled')} />
			{t('notifications.field.enabled')}
		</label>
		<label class="flex items-center gap-2.5 text-[0.8125rem]">
			<Switch bind:checked={draft.is_default} aria-label={t('notifications.field.default')} />
			{t('notifications.field.default')}
		</label>
	</div>
	<p class="text-xs text-text-tertiary">{t('notifications.field.default_help')}</p>
</div>

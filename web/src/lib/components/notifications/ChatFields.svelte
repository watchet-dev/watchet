<script lang="ts">
	// Slack or Mattermost, Discord and Google Chat fields (S16-CH-1, S16-CH-2): the incoming webhook
	// URL. The whole URL is a secret: a stored one shows only its host, an empty field keeps it, and
	// a pasted one replaces it.
	import type { ChatType } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { isPlainPublic } from '#lib/utils/address.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import type { ChannelDraft, ChannelErrors } from './channel.js';

	type Props = {
		draft: ChannelDraft;
		errors: ChannelErrors;
		type: ChatType;
		/** The host of the stored URL; undefined while adding. */
		host?: string;
		editing: boolean;
	};
	let { draft = $bindable(), errors, type, host, editing }: Props = $props();

	const examples = {
		slack: 'https://hooks.slack.com/services/…',
		discord: 'https://discord.com/api/webhooks/…',
		googlechat: 'https://chat.googleapis.com/v1/spaces/…'
	};
</script>

<Field
	id="ch-chat-url"
	label={t('notifications.field.chat_url')}
	help={editing && host
		? t('notifications.field.chat_url_keep', { host })
		: t(`notifications.field.chat_url_help.${type}`)}
	error={errors.url}
>
	<Input
		id="ch-chat-url"
		class="font-mono"
		type="url"
		autocomplete="off"
		bind:value={draft.url}
		required={!editing}
		maxlength={2048}
		placeholder={editing && host ? `${host}/…` : examples[type]}
		aria-invalid={!!errors.url}
		aria-describedby={errors.url ? 'ch-chat-url-error' : undefined}
	/>
</Field>
{#if isPlainPublic(draft.url)}
	<Callout tone="warning">{t('notifications.field.url_plain')}</Callout>
{/if}

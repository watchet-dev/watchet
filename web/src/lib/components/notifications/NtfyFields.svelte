<script lang="ts">
	// ntfy fields (S15-NTFY-1, S15-UI-2): the server, the topic and an optional token. A stored token
	// is never shown: an empty field keeps it, and a checkbox removes it.
	import { t } from '#lib/i18n/index.svelte.js';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { isPlainPublic } from '#lib/utils/address.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { NTFY_SERVER, type ChannelDraft, type ChannelErrors } from './channel.js';

	type Props = {
		draft: ChannelDraft;
		errors: ChannelErrors;
		/** The stored token, masked; undefined while none is stored. */
		masked?: string;
	};
	let { draft = $bindable(), errors, masked }: Props = $props();
</script>

<Field
	id="ch-server"
	label={t('notifications.field.server')}
	help={t('notifications.field.server_help')}
	error={errors.url}
>
	<Input
		id="ch-server"
		class="font-mono"
		type="url"
		bind:value={draft.url}
		maxlength={2048}
		placeholder={NTFY_SERVER}
		aria-invalid={!!errors.url}
		aria-describedby={errors.url ? 'ch-server-error' : undefined}
	/>
</Field>
{#if isPlainPublic(draft.url)}
	<Callout tone="warning">{t('notifications.field.url_plain')}</Callout>
{/if}
<Field
	id="ch-topic"
	label={t('notifications.field.topic')}
	help={t('notifications.field.topic_help')}
	error={errors.topic}
>
	<Input
		id="ch-topic"
		class="font-mono"
		bind:value={draft.topic}
		required
		maxlength={64}
		placeholder="watchet-k3v9q2"
		aria-invalid={!!errors.topic}
		aria-describedby={errors.topic ? 'ch-topic-error' : undefined}
	/>
</Field>
<Field
	id="ch-ntfy-token"
	label={t('notifications.field.ntfy_token')}
	optional
	help={masked
		? t('notifications.field.ntfy_token_keep', { masked })
		: t('notifications.field.ntfy_token_help')}
	error={errors.token}
>
	<Input
		id="ch-ntfy-token"
		class="font-mono"
		type="password"
		autocomplete="off"
		bind:value={draft.token}
		disabled={draft.clear_token}
		maxlength={256}
		placeholder={masked ?? 'tk_…'}
		aria-invalid={!!errors.token}
		aria-describedby={errors.token ? 'ch-ntfy-token-error' : undefined}
	/>
</Field>
{#if masked}
	<CheckboxField
		bind:checked={draft.clear_token}
		label={t('notifications.field.ntfy_token_clear')}
	/>
{/if}

<script lang="ts">
	// Telegram fields (S1-TG-1): bot token and chat id; name; enabled and default flags.
	import { t } from '#lib/i18n/index.svelte.js';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import type { ChannelDraft, ChannelErrors } from './channel.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Input } from '#lib/components/ui/input/index.js';

	type Props = { draft: ChannelDraft; errors: ChannelErrors; editing: boolean; masked?: string };
	let { draft = $bindable(), errors, editing, masked }: Props = $props();
</script>

<div class="space-y-4">
	{#if errors.form}
		<p
			role="alert"
			class="flex items-center gap-2 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-[13px]"
		>
			<CircleAlert class="size-4 shrink-0 text-danger" />{errors.form}
		</p>
	{/if}
	<Field id="ch-name" label={t('notifications.field.name')} error={errors.name}>
		<Input
			id="ch-name"
			
			bind:value={draft.name}
			required
			maxlength={100}
			placeholder={t('notifications.field.name_ph')}
			aria-invalid={!!errors.name}
		/>
	</Field>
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
	<div class="flex items-center gap-8 pt-1">
		<label class="flex items-center gap-2.5 text-[13px]">
			<Switch bind:checked={draft.enabled} aria-label={t('notifications.field.enabled')} />
			{t('notifications.field.enabled')}
		</label>
		<label class="flex items-center gap-2.5 text-[13px]">
			<Switch bind:checked={draft.is_default} aria-label={t('notifications.field.default')} />
			{t('notifications.field.default')}
		</label>
	</div>
	<p class="text-xs text-text-tertiary">{t('notifications.field.default_help')}</p>
</div>

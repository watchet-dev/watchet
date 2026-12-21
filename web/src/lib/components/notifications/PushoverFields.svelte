<script lang="ts">
	// Pushover fields (S16-PO-1, S16-CH-2): the application token and the user or group key, both
	// kept while the field stays empty, and the emergency priority for critical alerts with how often
	// it repeats and for how long at most.
	import type { PushoverConfig } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import {
		EXPIRE_CHOICES,
		RETRY_CHOICES,
		withValue,
		type ChannelDraft,
		type ChannelErrors
	} from './channel.js';

	type Props = {
		draft: ChannelDraft;
		errors: ChannelErrors;
		/** The stored config, keys masked; undefined while adding. */
		stored?: Partial<PushoverConfig>;
	};
	let { draft = $bindable(), errors, stored }: Props = $props();

	const options = (choices: number[], value: number) =>
		withValue(choices, value).map((s) => ({
			value: String(s),
			label: formatDurationShort(s * 1000)
		}));
</script>

<Field
	id="ch-po-token"
	label={t('notifications.field.po_token')}
	help={stored?.token
		? t('notifications.field.po_token_keep', { masked: stored.token })
		: t('notifications.field.po_token_help')}
	error={errors.token}
>
	<Input
		id="ch-po-token"
		class="font-mono"
		type="password"
		autocomplete="off"
		bind:value={draft.token}
		required={!stored?.token}
		maxlength={30}
		placeholder={stored?.token}
		aria-invalid={!!errors.token}
		aria-describedby={errors.token ? 'ch-po-token-error' : undefined}
	/>
</Field>
<Field
	id="ch-po-user"
	label={t('notifications.field.po_user')}
	help={stored?.user
		? t('notifications.field.po_user_keep', { masked: stored.user })
		: t('notifications.field.po_user_help')}
	error={errors.user}
>
	<Input
		id="ch-po-user"
		class="font-mono"
		type="password"
		autocomplete="off"
		bind:value={draft.user}
		required={!stored?.user}
		maxlength={30}
		placeholder={stored?.user}
		aria-invalid={!!errors.user}
		aria-describedby={errors.user ? 'ch-po-user-error' : undefined}
	/>
</Field>
<div class="space-y-1.5">
	<label class="flex items-center gap-2.5 text-[0.8125rem]">
		<Switch bind:checked={draft.emergency} aria-label={t('notifications.field.po_emergency')} />
		{t('notifications.field.po_emergency')}
	</label>
	<p class="text-xs text-text-tertiary">{t('notifications.field.po_emergency_help')}</p>
</div>
{#if draft.emergency}
	<div class="grid grid-cols-2 gap-4">
		<Field id="ch-po-retry" label={t('notifications.field.po_retry')} error={errors.retry_s}>
			<SelectInput
				id="ch-po-retry"
				bind:value={() => String(draft.retry_s), (v: string) => (draft.retry_s = Number(v))}
				options={options(RETRY_CHOICES, draft.retry_s)}
				invalid={!!errors.retry_s}
			/>
		</Field>
		<Field id="ch-po-expire" label={t('notifications.field.po_expire')} error={errors.expire_s}>
			<SelectInput
				id="ch-po-expire"
				bind:value={() => String(draft.expire_s), (v: string) => (draft.expire_s = Number(v))}
				options={options(EXPIRE_CHOICES, draft.expire_s)}
				invalid={!!errors.expire_s}
			/>
		</Field>
	</div>
{/if}

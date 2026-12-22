<script lang="ts">
	// Webhook fields (S15-WH-1, S15-UI-2): the URL, the method and the headers. Header values come
	// back masked; a masked row is sent as it came and the hub keeps the stored value.
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { isPlainPublic } from '#lib/utils/address.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import HeadersEditor from '#lib/components/sites/HeadersEditor.svelte';
	import { MAX_HEADERS, type ChannelDraft, type ChannelErrors } from './channel.js';

	type Props = { draft: ChannelDraft; errors: ChannelErrors };
	let { draft = $bindable(), errors }: Props = $props();

	const methods = [
		{ value: 'POST', label: 'POST' },
		{ value: 'PUT', label: 'PUT' }
	];
</script>

<div class="grid grid-cols-[1fr_7rem] gap-3">
	<Field
		id="ch-url"
		label={t('notifications.field.url')}
		help={t('notifications.field.url_help')}
		error={errors.url}
	>
		<Input
			id="ch-url"
			class="font-mono"
			type="url"
			bind:value={draft.url}
			required
			maxlength={2048}
			placeholder="https://hooks.example.com/watchet"
			aria-invalid={!!errors.url}
			aria-describedby={errors.url ? 'ch-url-error' : undefined}
		/>
	</Field>
	<Field id="ch-method" label={t('notifications.field.method')} error={errors.method}>
		<SelectInput
			id="ch-method"
			options={methods}
			bind:value={() => draft.method, (v: string) => (draft.method = v === 'PUT' ? 'PUT' : 'POST')}
			invalid={!!errors.method}
		/>
	</Field>
</div>
{#if isPlainPublic(draft.url)}
	<Callout tone="warning">{t('notifications.field.url_plain')}</Callout>
{/if}
<HeadersEditor
	bind:rows={draft.headers}
	error={errors.headers}
	max={MAX_HEADERS}
	help={t('notifications.field.headers_help')}
/>

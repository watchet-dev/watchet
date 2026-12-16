<script lang="ts">
	// Language and time zone of a channel's messages (S9-CH-1).
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import type { Lang } from '#lib/api/types/core.js';
	import type { ChannelDraft, ChannelErrors } from './channel.js';

	type Props = { draft: ChannelDraft; errors: ChannelErrors };
	let { draft = $bindable(), errors }: Props = $props();

	const zones = Intl.supportedValuesOf('timeZone');
	const langs: Lang[] = ['en', 'ru'];
</script>

<div class="space-y-1.5">
	<div class="grid grid-cols-2 gap-4">
		<Field id="ch-lang" label={t('notifications.field.lang')} error={errors.lang}>
			<SelectInput
				id="ch-lang"
				bind:value={() => draft.lang, (v: string) => (draft.lang = v === 'ru' ? 'ru' : 'en')}
				options={langs.map((l) => ({ value: l, label: t(`notifications.lang.${l}`) }))}
				invalid={!!errors.lang}
			/>
		</Field>
		<Field id="ch-tz" label={t('notifications.field.tz')} error={errors.tz}>
			<Input
				id="ch-tz"
				bind:value={draft.tz}
				list="ch-tz-list"
				required
				aria-invalid={!!errors.tz}
			/>
			<datalist id="ch-tz-list">
				{#each zones as z (z)}<option value={z}></option>{/each}
			</datalist>
		</Field>
	</div>
	<p class="text-xs text-text-tertiary">{t('notifications.field.locale_help')}</p>
</div>

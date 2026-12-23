<script lang="ts">
	// How a report goes out: everything or a summary, its language and the channels.
	import Field from '#lib/components/common/Field.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import CheckList from './CheckList.svelte';
	import type { Delivery } from './form.js';
	import type { ReportOptions } from './options.svelte.js';

	type Props = { value: Delivery; options: ReportOptions; errors: Record<string, string> };
	let { value = $bindable(), options, errors }: Props = $props();
</script>

<Field label={t('reports.form.form')} help={t(`reports.form.form_help.${value.form}`)}>
	<Segmented
		label={t('reports.form.form')}
		items={[
			{ id: 'full', label: t('reports.form.full') },
			{ id: 'summary', label: t('reports.form.summary') }
		]}
		bind:value={() => value.form, (v) => (value.form = v === 'summary' ? 'summary' : 'full')}
	/>
</Field>
<Field label={t('reports.form.lang')} error={errors.lang}>
	<Segmented
		label={t('reports.form.lang')}
		items={[
			{ id: 'en', label: 'English' },
			{ id: 'ru', label: 'Русский' }
		]}
		bind:value={() => value.lang, (v) => (value.lang = v === 'ru' ? 'ru' : 'en')}
	/>
</Field>
<Field label={t('reports.form.channels')} error={errors.channel_ids}>
	<CheckList
		items={options.channels}
		label={t('reports.form.channels')}
		empty={t('reports.form.no_channels')}
		bind:picked={value.channel_ids}
	/>
</Field>

<script lang="ts">
	// The job timeout in seconds, as the API takes it (S5-VAL-1: 60–21600), so no value is rounded;
	// the help line reads it back as minutes and hours.
	import Field from '#lib/components/common/Field.svelte';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration } from './format.js';

	type Props = { value: number; error: string };
	let { value = $bindable(), error }: Props = $props();
</script>

<Field
	id="job-timeout"
	label={t('backups.edit.timeout')}
	{error}
	help={Number.isInteger(value) ? duration(value * 1000) : ''}
	class="max-w-[12.5rem]"
>
	<NumberInput
		id="job-timeout"
		min="60"
		max="21600"
		step="60"
		unit={t('backups.edit.timeout_unit')}
		class="tabular-nums"
		bind:value
		aria-invalid={!!error}
	/>
</Field>

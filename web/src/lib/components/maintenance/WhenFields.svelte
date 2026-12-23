<script lang="ts">
	// Start, zone, length and the fields of a repeating window.
	import Field from '#lib/components/common/Field.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { WEEKDAYS, type WindowForm } from './form.js';

	type Props = { form: WindowForm; errors: Record<string, string> };
	let { form = $bindable(), errors }: Props = $props();
	const zones = Intl.supportedValuesOf('timeZone');

	function toggleDay(day: number) {
		form.weekdays = form.weekdays.includes(day)
			? form.weekdays.filter((d) => d !== day)
			: [...form.weekdays, day];
	}
</script>

<div class="grid gap-4 sm:grid-cols-2">
	<Field
		label={form.repeat === 'once' ? t('maintenance.form.start') : t('maintenance.form.first')}
		id="mw-start"
		help={form.repeat === 'monthly' ? t('maintenance.form.monthly_help') : undefined}
		error={errors.start}
	>
		<Input
			id="mw-start"
			type="datetime-local"
			aria-invalid={!!errors.start}
			bind:value={form.start}
		/>
	</Field>
	<Field label={t('maintenance.form.time_zone')} id="mw-tz" error={errors.time_zone}>
		<Input
			id="mw-tz"
			list="mw-tz-list"
			autocomplete="off"
			maxlength={64}
			aria-invalid={!!errors.time_zone}
			bind:value={form.time_zone}
		/>
		<datalist id="mw-tz-list">
			{#each zones as z (z)}<option value={z}></option>{/each}
		</datalist>
	</Field>
</div>
{#if form.repeat === 'weekly'}
	<Field label={t('maintenance.form.weekdays')} error={errors.weekdays}>
		<div class="flex flex-wrap gap-1.5">
			{#each WEEKDAYS as day (day)}
				{@const on = form.weekdays.includes(day)}
				<Button
					type="button"
					size="sm"
					variant={on ? 'default' : 'outline'}
					aria-pressed={on}
					onclick={() => toggleDay(day)}
				>
					{t(`maintenance.day.${day}`)}
				</Button>
			{/each}
		</div>
	</Field>
{/if}
<div class="grid gap-4 sm:grid-cols-2">
	<Field label={t('maintenance.form.length')} id="mw-hours" error={errors.duration_min}>
		<div class="flex items-center gap-2 text-sm text-text-secondary">
			<Input
				id="mw-hours"
				inputmode="numeric"
				class="w-16"
				aria-invalid={!!errors.duration_min}
				bind:value={form.hours}
			/>
			{t('maintenance.form.hours')}
			<Input
				inputmode="numeric"
				class="w-16"
				aria-label={t('maintenance.form.minutes')}
				aria-invalid={!!errors.duration_min}
				bind:value={form.minutes}
			/>
			{t('maintenance.form.minutes')}
		</div>
	</Field>
	{#if form.repeat !== 'once'}
		<Field label={t('maintenance.form.until')} id="mw-until" optional error={errors.until}>
			<Input id="mw-until" type="date" aria-invalid={!!errors.until} bind:value={form.until} />
		</Field>
	{/if}
</div>

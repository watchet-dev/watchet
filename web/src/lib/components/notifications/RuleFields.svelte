<script lang="ts">
	// Shared fields of a rule: name, threshold, duration, repeat, channels, enabled.
	import { draftOfNum, numOfDraft } from '#lib/utils/stepper.js';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import Field from '#lib/components/common/Field.svelte';
	import { thresholdUnit } from './kinds.js';
	import { repeatOptions, type RuleDraft, type RuleErrors } from './rule.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';

	type Props = {
		draft: RuleDraft;
		errors: RuleErrors;
		kind: string;
		hasThreshold: boolean;
		/** The threshold is the warning days of one certificate, empty for the common ones. */
		warnDays?: boolean;
		mandatory: boolean;
		channels: Channel[];
	};
	let {
		draft = $bindable(),
		errors,
		kind,
		hasThreshold,
		warnDays = false,
		mandatory,
		channels
	}: Props = $props();

	function toggleChannel(id: string, on: boolean) {
		draft.channel_ids = on ? [...draft.channel_ids, id] : draft.channel_ids.filter((x) => x !== id);
	}
</script>

<div class="space-y-4">
	<Field id="r-name" label={t('notifications.field.name')} error={errors.name}>
		<Input id="r-name" bind:value={draft.name} maxlength={100} aria-invalid={!!errors.name} />
	</Field>
	<div class="grid grid-cols-3 gap-4">
		{#if hasThreshold}
			<Field
				id="r-threshold"
				label={t('notifications.field.threshold', { unit: thresholdUnit(kind) })}
				error={errors.threshold}
			>
				<NumberInput
					id="r-threshold"
					step="any"
					bind:value={() => numOfDraft(draft.threshold), (v) => (draft.threshold = draftOfNum(v))}
					aria-invalid={!!errors.threshold}
				/>
			</Field>
		{:else if warnDays}
			<Field
				id="r-threshold"
				label={t('notifications.field.warn_days')}
				help={t('notifications.field.warn_days_help')}
				error={errors.threshold}
			>
				<NumberInput
					id="r-threshold"
					min="1"
					max="365"
					step="1"
					bind:value={
						() => (Number(draft.threshold) ? Number(draft.threshold) : null),
						(v) => (draft.threshold = draftOfNum(v) || '0')
					}
					aria-invalid={!!errors.threshold}
				/>
			</Field>
		{/if}
		<Field
			id="r-duration"
			label={t('notifications.field.duration')}
			help={t('notifications.field.duration_help')}
			error={errors.duration_s}
		>
			<NumberInput
				id="r-duration"
				min="0"
				max="1440"
				step="any"
				bind:value={
					() => numOfDraft(draft.duration_min), (v) => (draft.duration_min = draftOfNum(v))
				}
				aria-invalid={!!errors.duration_s}
			/>
		</Field>
		<Field id="r-repeat" label={t('notifications.field.repeat')} error={errors.repeat_s}>
			<SelectInput
				id="r-repeat"
				bind:value={() => String(draft.repeat_s), (v: string) => (draft.repeat_s = Number(v))}
				options={repeatOptions.map((s) => ({
					value: String(s),
					label: s ? formatDurationShort(s * 1000) : t('notifications.rule.repeat_off')
				}))}
			/>
		</Field>
	</div>
	<fieldset>
		<legend class="mb-1.5 text-[0.8125rem] leading-[1.125rem] font-medium text-text-secondary">
			{t('notifications.field.channels')}
		</legend>
		{#if channels.length}
			<div class="flex flex-wrap gap-x-5 gap-y-2">
				{#each channels as c (c.id)}
					<label class="flex items-center gap-2 text-[0.8125rem]">
						<Checkbox
							checked={draft.channel_ids.includes(c.id)}
							onCheckedChange={(v: boolean) => toggleChannel(c.id, v)}
						/>
						{c.name}
					</label>
				{/each}
			</div>
		{/if}
		<p class="mt-1.5 text-xs {errors.channel_ids ? 'text-danger' : 'text-text-tertiary'}">
			{errors.channel_ids ??
				t(
					mandatory ? 'notifications.field.channels_required' : 'notifications.field.channels_help'
				)}
		</p>
	</fieldset>
	<label class="flex items-center gap-2.5 text-[0.8125rem]">
		<Switch
			bind:checked={draft.enabled}
			aria-label={t('notifications.field.enabled')}
			disabled={mandatory}
		/>
		{t('notifications.field.enabled')}
	</label>
</div>

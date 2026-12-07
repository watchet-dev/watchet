<script lang="ts">
	// Shared fields of a rule: name, threshold, duration, repeat, channels, enabled.
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration } from '../overview/format.js';
	import Field from './Field.svelte';
	import { thresholdUnit } from './kinds.js';
	import { repeatOptions, type RuleDraft, type RuleErrors } from './rule.js';
	import Toggle from './Toggle.svelte';
	import { inputCls, selectCls } from './ui.js';

	type Props = {
		draft: RuleDraft;
		errors: RuleErrors;
		kind: string;
		hasThreshold: boolean;
		mandatory: boolean;
		channels: Channel[];
	};
	let { draft = $bindable(), errors, kind, hasThreshold, mandatory, channels }: Props = $props();

	function toggleChannel(id: string, on: boolean) {
		draft.channel_ids = on ? [...draft.channel_ids, id] : draft.channel_ids.filter((x) => x !== id);
	}
</script>

<div class="space-y-4">
	<Field id="r-name" label={t('notifications.field.name')} error={errors.name}>
		<input
			id="r-name"
			class={inputCls}
			bind:value={draft.name}
			maxlength="100"
			aria-invalid={!!errors.name}
		/>
	</Field>
	<div class="grid grid-cols-3 gap-4">
		{#if hasThreshold}
			<Field
				id="r-threshold"
				label={t('notifications.field.threshold', { unit: thresholdUnit(kind) })}
				error={errors.threshold}
			>
				<input
					id="r-threshold"
					type="number"
					step="any"
					class={inputCls}
					bind:value={draft.threshold}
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
			<input
				id="r-duration"
				type="number"
				min="0"
				max="1440"
				step="any"
				class={inputCls}
				bind:value={draft.duration_min}
				aria-invalid={!!errors.duration_s}
			/>
		</Field>
		<Field id="r-repeat" label={t('notifications.field.repeat')} error={errors.repeat_s}>
			<select id="r-repeat" class={selectCls} bind:value={draft.repeat_s}>
				{#each repeatOptions as s (s)}
					<option value={s}>{s ? duration(s * 1000) : t('notifications.rule.repeat_off')}</option>
				{/each}
			</select>
		</Field>
	</div>
	<fieldset>
		<legend class="mb-1.5 text-[13px] leading-[18px] font-medium text-text-secondary">
			{t('notifications.field.channels')}
		</legend>
		{#if channels.length}
			<div class="flex flex-wrap gap-x-5 gap-y-2">
				{#each channels as c (c.id)}
					<label class="flex items-center gap-2 text-[13px]">
						<input
							type="checkbox"
							class="size-4 accent-brand-blue"
							checked={draft.channel_ids.includes(c.id)}
							onchange={(e) => toggleChannel(c.id, e.currentTarget.checked)}
						/>
						{c.name}
					</label>
				{/each}
			</div>
		{/if}
		<p class="mt-1.5 text-xs {errors.channel_ids ? 'text-danger' : 'text-text-tertiary'}">
			{errors.channel_ids ?? t('notifications.field.channels_help')}
		</p>
	</fieldset>
	<label class="flex items-center gap-2.5 text-[13px]">
		<Toggle
			bind:checked={draft.enabled}
			label={t('notifications.field.enabled')}
			disabled={mandatory}
		/>
		{t('notifications.field.enabled')}
	</label>
</div>

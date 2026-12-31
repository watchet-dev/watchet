<script lang="ts">
	// The Alerts section of the project settings: the lowest level, the environments and the spike alert (S24-UI-2).
	import { LEVELS, type Level } from '#lib/api/types/errors.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { label } from '#lib/components/common/styles.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { fieldErr } from './format.js';
	import type { SpikeAlert } from './spikeAlert.svelte.js';

	type Props = {
		value: { min_alert_level: Level; envs: string };
		spikes: SpikeAlert;
		canAlert: boolean;
		err: unknown;
	};
	let { value = $bindable(), spikes, canAlert, err }: Props = $props();
</script>

<div>
	<span class={label}>{t('errors.field.min_level')}</span>
	<Segmented
		items={LEVELS.map((l) => ({ id: l, label: t(`errors.level.${l}`) }))}
		bind:value={
			() => value.min_alert_level,
			(x: string) => (value.min_alert_level = LEVELS.find((l) => l === x) ?? value.min_alert_level)
		}
		label={t('errors.field.min_level')}
	/>
</div>
<div>
	<label class={label} for="ps-envs">{t('errors.field.alert_envs')}</label>
	{#if fieldErr(err, 'alert_envs')}
		<p class="text-xs text-danger">{fieldErr(err, 'alert_envs')}</p>
	{/if}
	<p class="mt-0 mb-1.5 text-xs text-text-tertiary">{t('errors.field.alert_envs.help')}</p>
	<Textarea id="ps-envs" class="font-mono text-xs" bind:value={value.envs}></Textarea>
</div>
<div>
	<SwitchField
		bind:checked={spikes.on}
		disabled={!spikes.ready || !canAlert}
		label={t('errors.field.spikes')}
		hint={t(canAlert ? 'errors.field.spikes.help' : 'errors.field.spikes.denied')}
	/>
	{#if spikes.error}
		<p class="mt-1.5 text-xs text-danger">{errorMessage(spikes.error, 'notifications')}</p>
	{/if}
</div>

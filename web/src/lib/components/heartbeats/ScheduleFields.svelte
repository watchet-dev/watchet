<script lang="ts">
	// Schedule fields of the heartbeat sheet (S10-HB-1): a period, or a cron expression in a time zone
	// with its next runs, and the grace.
	import Field from '#lib/components/common/Field.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import SpanInput from './SpanInput.svelte';
	import { cronPreview, type HeartbeatForm } from './form.js';

	type Props = { form: HeartbeatForm; errors: Record<string, string> };
	let { form = $bindable(), errors }: Props = $props();

	const zones = Intl.supportedValuesOf('timeZone');
	const kinds = $derived([
		{ id: 'period', label: t('heartbeats.form.kind_period') },
		{ id: 'cron', label: t('heartbeats.form.kind_cron') }
	]);
	const preview = $derived(form.kind === 'cron' ? cronPreview(form.cron, form.tz, Date.now()) : []);
</script>

<Field label={t('heartbeats.form.schedule')} error={errors.schedule_kind}>
	<Segmented
		items={kinds}
		label={t('heartbeats.form.schedule')}
		bind:value={() => form.kind, (v: string) => (form.kind = v === 'cron' ? 'cron' : 'period')}
	/>
</Field>

{#if form.kind === 'period'}
	<Field
		label={t('heartbeats.form.period')}
		id="hb-period"
		help={t('heartbeats.form.period_help')}
		error={errors.period_s}
	>
		<SpanInput
			id="hb-period"
			invalid={!!errors.period_s}
			bind:value={form.period}
			bind:unit={form.periodUnit}
		/>
	</Field>
{:else}
	<Field
		label={t('heartbeats.form.cron')}
		id="hb-cron"
		help={t('heartbeats.form.cron_help')}
		error={errors.cron}
	>
		<Input
			id="hb-cron"
			class="font-mono"
			spellcheck="false"
			autocomplete="off"
			maxlength={100}
			aria-invalid={!!errors.cron}
			bind:value={form.cron}
		/>
	</Field>
	<Field label={t('heartbeats.form.time_zone')} id="hb-tz" error={errors.time_zone}>
		<Input
			id="hb-tz"
			list="hb-tz-list"
			autocomplete="off"
			maxlength={64}
			aria-invalid={!!errors.time_zone}
			bind:value={form.tz}
		/>
		<datalist id="hb-tz-list">
			{#each zones as z (z)}<option value={z}></option>{/each}
		</datalist>
	</Field>
	{#if preview.length}
		<div>
			<p class="text-xs text-text-secondary">
				{t('heartbeats.form.next_runs', { tz: form.tz.trim() })}
			</p>
			<ul class="mt-1 space-y-0.5 text-[0.8125rem] text-text-primary tabular-nums">
				{#each preview as ms (ms)}<li>{formatDateTime(ms, form.tz.trim())}</li>{/each}
			</ul>
		</div>
	{/if}
{/if}

<Field
	label={t('heartbeats.form.grace')}
	id="hb-grace"
	help={t('heartbeats.form.grace_help')}
	error={errors.grace_s}
>
	<SpanInput
		id="hb-grace"
		invalid={!!errors.grace_s}
		bind:value={form.grace}
		bind:unit={form.graceUnit}
	/>
</Field>

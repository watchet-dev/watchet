<script lang="ts">
	// Agent config fields (S3-CFG-1): intervals, mount and interface filters, Docker. Shared by the
	// add dialog and the settings tab; the parent owns the form and sends it.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import type { FieldError } from '#lib/api/http.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ConfigForm } from './config.js';
	import { offlineAfter } from './metrics.js';

	type Props = { form: ConfigForm; errors: Record<string, FieldError>; dockerHint: string };
	let { form = $bindable(), errors, dockerHint }: Props = $props();
</script>

<div class="grid grid-cols-3 gap-4">
	<Field
		label={t('servers.field.sample_interval')}
		help="5–60"
		error={errors.sample_interval_s?.message}
	>
		{#snippet children(id)}
			<NumberInput {id} min="5" max="60" bind:value={form.sample_interval_s} />
		{/snippet}
	</Field>
	<Field
		label={t('servers.field.send_interval')}
		help="10–300"
		error={errors.send_interval_s?.message}
	>
		{#snippet children(id)}
			<NumberInput {id} min="10" max="300" bind:value={form.send_interval_s} />
		{/snippet}
	</Field>
	<Field
		label={t('servers.field.disk_interval')}
		help="10–3600"
		error={errors.disk_interval_s?.message}
	>
		{#snippet children(id)}
			<NumberInput {id} min="10" max="3600" bind:value={form.disk_interval_s} />
		{/snippet}
	</Field>
</div>
<p class="text-xs text-text-tertiary">
	{t('servers.field.offline_after', {
		s: offlineAfter(Number(form.send_interval_s), Number(form.sample_interval_s))
	})}
</p>
<Field
	label={t('servers.field.mounts_exclude')}
	help={t('servers.field.patterns_hint')}
	error={errors.mounts_exclude?.message}
>
	{#snippet children(id)}<Input {id} class="font-mono" bind:value={form.mounts_exclude} />{/snippet}
</Field>
<Field
	label={t('servers.field.nic_exclude')}
	help={t('servers.field.patterns_hint')}
	error={errors.nic_exclude?.message}
>
	{#snippet children(id)}<Input {id} class="font-mono" bind:value={form.nic_exclude} />{/snippet}
</Field>
<CheckboxField
	bind:checked={form.docker_enabled}
	label={t('servers.field.docker')}
	hint={dockerHint}
/>
<CheckboxField
	bind:checked={form.docker_alert_removed}
	disabled={!form.docker_enabled}
	label={t('servers.field.docker_alert_removed')}
	hint={t('servers.field.docker_alert_removed_hint')}
/>
<CheckboxField
	bind:checked={form.docker_history}
	disabled={!form.docker_enabled}
	label={t('servers.field.docker_history')}
	hint={t('servers.field.docker_history_hint')}
/>

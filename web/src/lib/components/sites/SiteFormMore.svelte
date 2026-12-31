<script lang="ts">
	// Advanced fields of the add/edit site sheet: headers and TLS (HTTP only), alerting thresholds,
	// tags, mute.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import { zoneName } from '#lib/utils/time.js';
	import HeadersEditor from './HeadersEditor.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { canCheckSsl, type SiteForm } from './form.js';

	type Props = {
		form: SiteForm;
		errors: Record<string, string>;
		/** The "Mute until" input: a half-typed date shows only in its `validity`. */
		muteInput?: HTMLInputElement | null;
	};
	let { form = $bindable(), errors, muteInput = $bindable(null) }: Props = $props();
	const sslPossible = $derived(canCheckSsl(form));
	// The domain is checked through the certificate target (S12-CFG-1).
	const domainPossible = $derived(sslPossible && form.check_ssl);
</script>

{#if form.type === 'http'}
	<HeadersEditor bind:rows={form.headers} error={errors.headers} />

	<div class="flex flex-col gap-3">
		<SwitchField bind:checked={form.follow_redirects} label={t('sites.form.follow_redirects')} />
		<SwitchField
			bind:checked={form.tls_skip_verify}
			label={t('sites.form.tls_skip_verify')}
			hint={t('sites.form.tls_skip_verify_hint')}
		/>
		<SwitchField
			bind:checked={form.check_ssl}
			disabled={!sslPossible}
			label={t('sites.form.check_ssl')}
			hint={sslPossible ? t('sites.form.check_ssl_hint') : t('sites.form.check_ssl_off')}
		/>
		{#if errors.check_ssl}<span class="text-xs text-danger">{errors.check_ssl}</span>{/if}
		<SwitchField
			bind:checked={form.check_domain}
			disabled={!domainPossible}
			label={t('sites.form.check_domain')}
			hint={domainPossible ? t('sites.form.check_domain_hint') : t('sites.form.check_domain_off')}
		/>
		{#if errors.check_domain}<span class="text-xs text-danger">{errors.check_domain}</span>{/if}
	</div>
{/if}

<div class="grid grid-cols-2 gap-3">
	<Field
		label={t('sites.form.fail_threshold')}
		id="site-fails"
		help={t('sites.form.fail_threshold_hint')}
		error={errors.fail_threshold}
	>
		<NumberInput
			id="site-fails"
			aria-invalid={!!errors.fail_threshold}
			min="1"
			max="10"
			bind:value={form.fail_threshold}
		/>
	</Field>
	<Field
		label={t('sites.form.latency_threshold')}
		id="site-slow"
		help={t('sites.form.latency_threshold_hint')}
		error={errors.latency_threshold_ms}
	>
		<NumberInput
			id="site-slow"
			aria-invalid={!!errors.latency_threshold_ms}
			min="0"
			max="60000"
			step="100"
			bind:value={form.latency_threshold_ms}
		/>
	</Field>
</div>

<Field
	label={t('sites.form.tags')}
	id="site-tags"
	optional
	help={t('sites.form.tags_hint')}
	error={errors.tags}
>
	<Input id="site-tags" aria-invalid={!!errors.tags} bind:value={form.tags} />
</Field>

<Field
	label={t('sites.form.mute_until')}
	id="site-mute"
	optional
	help="{t('sites.form.mute_until_hint')} {t('common.zone.yours', { zone: zoneName() })}"
	error={errors.muted_until_ms}
>
	<Input
		id="site-mute"
		aria-invalid={!!errors.muted_until_ms}
		type="datetime-local"
		bind:value={form.muted_until}
		bind:ref={() => muteInput, (el) => (muteInput = el)}
	/>
</Field>

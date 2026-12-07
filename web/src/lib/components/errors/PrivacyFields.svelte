<script lang="ts">
	// Scrubbing toggles (spec 4.5): private by default; any developer may loosen them per project, and
	// each change is audited.
	import type { IpMode } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Choice from './Choice.svelte';
	import Toggle from './Toggle.svelte';
	import { label } from './ui.js';

	type Privacy = {
		scrub_enabled: boolean;
		ip_mode: IpMode;
		keep_email: boolean;
		keep_extra: boolean;
		alert_include_message: boolean;
	};
	type Props = { value: Privacy };
	let { value = $bindable() }: Props = $props();

	const IP: IpMode[] = ['truncate', 'full', 'none'];
</script>

<div class="divide-y divide-border-subtle">
	<Toggle
		bind:checked={value.scrub_enabled}
		label={t('errors.privacy.scrub')}
		help={t('errors.privacy.scrub.help')}
	/>
	<div class="py-3">
		<span class={label}>{t('errors.privacy.ip')}</span>
		<Choice
			bind:value={value.ip_mode}
			label={t('errors.privacy.ip')}
			options={IP.map((m) => ({ value: m, label: t(`errors.privacy.ip.${m}`) }))}
		/>
	</div>
	<Toggle
		bind:checked={value.keep_email}
		label={t('errors.privacy.email')}
		help={t('errors.privacy.email.help')}
	/>
	<Toggle
		bind:checked={value.keep_extra}
		label={t('errors.privacy.extra')}
		help={t('errors.privacy.extra.help')}
	/>
	<Toggle
		bind:checked={value.alert_include_message}
		label={t('errors.privacy.alert_message')}
		help={t('errors.privacy.alert_message.help')}
	/>
</div>

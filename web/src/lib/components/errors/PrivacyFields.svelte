<script lang="ts">
	// Scrubbing toggles (spec 4.5): private by default; any developer may loosen them per project, and
	// each change is audited.
	import type { IpMode } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { label } from '#lib/components/common/styles.js';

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
	<SwitchField
		class="py-3"
		bind:checked={value.scrub_enabled}
		label={t('errors.privacy.scrub')}
		hint={t('errors.privacy.scrub.help')}
	/>
	<div class="py-3">
		<span class={label}>{t('errors.privacy.ip')}</span>
		<Segmented
			items={IP.map((m) => ({ id: m, label: t(`errors.privacy.ip.${m}`) }))}
			bind:value={
				() => value.ip_mode,
				(x: string) => (value.ip_mode = IP.find((m) => m === x) ?? value.ip_mode)
			}
			label={t('errors.privacy.ip')}
		/>
	</div>
	<SwitchField
		class="py-3"
		bind:checked={value.keep_email}
		label={t('errors.privacy.email')}
		hint={t('errors.privacy.email.help')}
	/>
	<SwitchField
		class="py-3"
		bind:checked={value.keep_extra}
		label={t('errors.privacy.extra')}
		hint={t('errors.privacy.extra.help')}
	/>
	<SwitchField
		class="py-3"
		bind:checked={value.alert_include_message}
		label={t('errors.privacy.alert_message')}
		hint={t('errors.privacy.alert_message.help')}
	/>
</div>

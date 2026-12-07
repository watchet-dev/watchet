<script lang="ts">
	// The password re-entry of a confirm-token action (04-security.md, "Confirm tokens").
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from './Field.svelte';

	type Props = { value: string; error?: string; id?: string; help?: string };
	let {
		value = $bindable(),
		error,
		id = 'confirm-password',
		help = t('common.confirm.password_help')
	}: Props = $props();
</script>

<Field {id} label={t('common.confirm.password')} {help} {error}>
	<Input
		{id}
		type="password"
		autocomplete="current-password"
		bind:value
		aria-invalid={error ? 'true' : undefined}
		aria-describedby={error ? `${id}-error` : undefined}
	/>
</Field>

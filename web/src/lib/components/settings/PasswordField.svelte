<script lang="ts">
	// The password re-entry of a confirm-token action (04-security.md, "Confirm tokens").
	import Field from './Field.svelte';
	import TextInput from './TextInput.svelte';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { value: string; error?: string; id?: string };
	let { value = $bindable(), error, id = 'confirm-password' }: Props = $props();
</script>

<Field
	{id}
	label={t('settings.confirm.password')}
	help={t('settings.confirm.password_help')}
	{error}
>
	<TextInput
		{id}
		type="password"
		autocomplete="current-password"
		bind:value
		invalid={!!error}
		aria-describedby={error ? `${id}-error` : undefined}
	/>
</Field>

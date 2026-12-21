<script lang="ts">
	// The authenticator code of a user with two-factor sign-in on (S18-CNF-1). With `recovery` the
	// label and help also offer a recovery code (sign-in and turning TOTP off, S18-OTP-2).
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from './Field.svelte';

	type Props = {
		value: string;
		error?: string;
		id?: string;
		recovery?: boolean;
		autofocus?: boolean;
	};
	let {
		value = $bindable(),
		error,
		id = 'confirm-code',
		recovery = false,
		autofocus = false
	}: Props = $props();
</script>

<Field
	{id}
	label={t(recovery ? 'common.totp.code_or_recovery' : 'common.totp.code')}
	help={t(recovery ? 'common.totp.recovery_help' : 'common.totp.code_help')}
	{error}
>
	<Input
		{id}
		bind:value
		{autofocus}
		autocomplete="one-time-code"
		inputmode={recovery ? 'text' : 'numeric'}
		spellcheck="false"
		maxlength={recovery ? 16 : 8}
		class="font-mono tracking-wider"
		aria-invalid={error ? 'true' : undefined}
		aria-describedby={error ? `${id}-error` : undefined}
	/>
</Field>

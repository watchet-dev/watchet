<script lang="ts">
	// The signed-out half of `/invite`: name and the password twice. The account gets the invited
	// email, so there is no email field. `onsubmit` answers with field errors from the hub.
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Input } from '#lib/components/ui/input/index.js';

	type Props = {
		email: string;
		busy: boolean;
		onsubmit: (name: string, password: string) => Promise<Record<string, string>>;
	};
	let { email, busy, onsubmit }: Props = $props();

	let name = $state('');
	let password = $state('');
	let repeat = $state('');
	let fields = $state<Record<string, string>>({});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (password !== repeat) {
			fields = { repeat: t('account.password.mismatch') };
			return;
		}
		fields = {};
		fields = await onsubmit(name.trim(), password);
	}
</script>

<form class="grid gap-4" onsubmit={submit} novalidate>
	<Field id="inv-email" label={t('auth.login.email')}>
		<Input id="inv-email" type="email" value={email} autocomplete="username" readonly />
	</Field>
	<Field id="inv-name" label={t('auth.invite.name')} error={fields.name}>
		<Input
			id="inv-name"
			autocomplete="name"
			required
			bind:value={name}
			aria-invalid={fields.name ? 'true' : undefined}
		/>
	</Field>
	<Field
		id="inv-pw"
		label={t('auth.login.password')}
		help={t('account.password.rule')}
		error={fields.password}
	>
		<Input
			id="inv-pw"
			type="password"
			autocomplete="new-password"
			minlength={10}
			required
			bind:value={password}
			aria-invalid={fields.password ? 'true' : undefined}
		/>
	</Field>
	<Field id="inv-rep" label={t('auth.invite.repeat')} error={fields.repeat}>
		<Input
			id="inv-rep"
			type="password"
			autocomplete="new-password"
			required
			bind:value={repeat}
			aria-invalid={fields.repeat ? 'true' : undefined}
		/>
	</Field>
	<Button type="submit" size="lg" loading={busy} disabled={!name.trim() || !password || !repeat}>
		{t('auth.invite.create')}
	</Button>
</form>

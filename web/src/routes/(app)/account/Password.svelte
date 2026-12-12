<script lang="ts">
	// Password change (route 12): needs the current password; signs out every other session.
	import { ApiError, api } from '#lib/api/http.js';
	import type { PasswordChange } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { fieldErrors } from '#lib/utils/errors.js';
	import Section from './Section.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Input } from '#lib/components/ui/input/index.js';

	let current = $state('');
	let next = $state('');
	let repeat = $state('');
	let busy = $state(false);
	let done = $state(false);
	let fields = $state<Record<string, string>>({});
	let error = $state<unknown>(null);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		done = false;
		error = null;
		fields = {};
		if (next !== repeat) {
			fields = { repeat: t('account.password.mismatch') };
			return;
		}
		busy = true;
		try {
			await api.post<void>('/account/password', { current, new: next } satisfies PasswordChange);
			current = next = repeat = '';
			done = true;
		} catch (err) {
			if (err instanceof ApiError && err.code === 'password_invalid')
				fields = { current: t('account.password.wrong') };
			else fields = fieldErrors(err);
			if (!Object.keys(fields).length) error = err;
		} finally {
			busy = false;
		}
	}
</script>

<Section title={t('account.password.title')} text={t('account.password.text')}>
	<form class="grid gap-4" onsubmit={submit} novalidate>
		<div class="grid grid-cols-3 gap-4">
			<Field id="pw-cur" label={t('account.password.current')} error={fields.current}>
				<Input
					id="pw-cur"
					type="password"
					bind:value={current}
					autocomplete="current-password"
					aria-invalid={fields.current ? 'true' : undefined}
				/>
			</Field>
			<Field id="pw-new" label={t('account.password.new')} error={fields.new}>
				<Input
					id="pw-new"
					type="password"
					bind:value={next}
					autocomplete="new-password"
					minlength={10}
					aria-invalid={fields.new ? 'true' : undefined}
					aria-describedby="pw-help"
				/>
			</Field>
			<Field id="pw-rep" label={t('account.password.repeat')} error={fields.repeat}>
				<Input
					id="pw-rep"
					type="password"
					bind:value={repeat}
					autocomplete="new-password"
					aria-invalid={fields.repeat ? 'true' : undefined}
				/>
			</Field>
		</div>
		<p id="pw-help" class="-mt-2 text-xs text-text-tertiary">{t('account.password.rule')}</p>
		{#if error}<ErrorState {error} compact />{/if}
		<div class="flex items-center gap-3">
			<Button variant="outline" type="submit" disabled={busy || !current || !next || !repeat}>
				{t('account.password.submit')}
			</Button>
			{#if done}<span role="status" class="text-[0.8125rem] text-success">
					{t('account.password.done')}
				</span>{/if}
		</div>
	</form>
</Section>

<script lang="ts">
	// Password change (route 12): needs the current password; signs out every other session.
	import { ApiError, api } from '#lib/api/http.js';
	import type { PasswordChange } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { fieldErrors } from '#lib/components/common/errors.js';
	import { btn, fieldError, input, label } from '#lib/components/common/styles.js';
	import Section from './Section.svelte';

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
			<div>
				<label for="pw-cur" class={label}>{t('account.password.current')}</label>
				<input
					id="pw-cur"
					type="password"
					class={input}
					bind:value={current}
					autocomplete="current-password"
					aria-invalid={fields.current ? 'true' : undefined}
				/>
				{#if fields.current}<p class={fieldError}>{fields.current}</p>{/if}
			</div>
			<div>
				<label for="pw-new" class={label}>{t('account.password.new')}</label>
				<input
					id="pw-new"
					type="password"
					class={input}
					bind:value={next}
					autocomplete="new-password"
					minlength={10}
					aria-invalid={fields.new ? 'true' : undefined}
					aria-describedby="pw-help"
				/>
				{#if fields.new}<p class={fieldError}>{fields.new}</p>{/if}
			</div>
			<div>
				<label for="pw-rep" class={label}>{t('account.password.repeat')}</label>
				<input
					id="pw-rep"
					type="password"
					class={input}
					bind:value={repeat}
					autocomplete="new-password"
					aria-invalid={fields.repeat ? 'true' : undefined}
				/>
				{#if fields.repeat}<p class={fieldError}>{fields.repeat}</p>{/if}
			</div>
		</div>
		<p id="pw-help" class="-mt-2 text-xs text-text-tertiary">{t('account.password.rule')}</p>
		{#if error}<ErrorState {error} compact />{/if}
		<div class="flex items-center gap-3">
			<button
				type="submit"
				class={btn('secondary')}
				disabled={busy || !current || !next || !repeat}
			>
				{t('account.password.submit')}
			</button>
			{#if done}<span role="status" class="text-[13px] text-success">
					{t('account.password.done')}
				</span>{/if}
		</div>
	</form>
</Section>

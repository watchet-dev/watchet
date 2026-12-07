<script lang="ts">
	// Name and time zone (PATCH /account); the e-mail is read-only (no route changes it).
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { fieldErrors } from '#lib/components/common/errors.js';
	import { btn, fieldError, input, label } from '#lib/components/common/styles.js';
	import Section from './Section.svelte';

	const user = $derived(auth.me!.user);
	let name = $derived(user.name);
	let tz = $derived(user.tz);
	let busy = $state(false);
	let saved = $state(false);
	let fields = $state<Record<string, string>>({});
	let error = $state<unknown>(null);

	const zones = Intl.supportedValuesOf('timeZone');
	const dirty = $derived(name.trim() !== user.name || tz !== user.tz);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		saved = false;
		fields = {};
		error = null;
		try {
			await auth.updateAccount({ name: name.trim(), tz });
			saved = true;
		} catch (err) {
			fields = fieldErrors(err);
			if (!Object.keys(fields).length) error = err;
		} finally {
			busy = false;
		}
	}
</script>

<Section title={t('account.profile.title')}>
	<form class="grid gap-4" onsubmit={submit} novalidate>
		<div class="grid grid-cols-2 gap-4">
			<div>
				<label for="acc-name" class={label}>{t('account.profile.name')}</label>
				<input
					id="acc-name"
					class={input}
					bind:value={name}
					required
					maxlength={80}
					autocomplete="name"
					aria-invalid={fields.name ? 'true' : undefined}
				/>
				{#if fields.name}<p class={fieldError}>{fields.name}</p>{/if}
			</div>
			<div>
				<label for="acc-email" class={label}>{t('account.profile.email')}</label>
				<input id="acc-email" class={input} value={user.email} readonly disabled />
			</div>
			<div>
				<label for="acc-tz" class={label}>{t('account.profile.tz')}</label>
				<input
					id="acc-tz"
					class={input}
					bind:value={tz}
					list="acc-tz-list"
					required
					aria-invalid={fields.tz ? 'true' : undefined}
				/>
				<datalist id="acc-tz-list">
					{#each zones as z (z)}<option value={z}></option>{/each}
				</datalist>
				{#if fields.tz}<p class={fieldError}>{fields.tz}</p>{/if}
			</div>
		</div>
		{#if error}<ErrorState {error} compact />{/if}
		<div class="flex items-center gap-3">
			<button type="submit" class={btn('primary')} disabled={busy || !dirty || !name.trim()}>
				{t('common.save')}
			</button>
			{#if saved && !dirty}<span role="status" class="text-[13px] text-success">
					{t('account.saved')}
				</span>{/if}
		</div>
	</form>
</Section>

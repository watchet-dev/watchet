<script lang="ts">
	// Name and time zone (PATCH /account); the e-mail is read-only (no route changes it).
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { fieldErrors } from '#lib/utils/errors.js';
	import Section from './Section.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import ZoneInput from '#lib/components/common/ZoneInput.svelte';
	import { Input } from '#lib/components/ui/input/index.js';

	const user = $derived(auth.me!.user);
	// The saved values by themselves: only a change of theirs refills a field, not every reload of /me.
	const savedName = $derived(user.name);
	const savedTz = $derived(user.tz);
	let name = $derived(savedName);
	let tz = $derived(savedTz);
	let busy = $state(false);
	let saved = $state(false);
	let fields = $state<Record<string, string>>({});
	let error = $state<unknown>(null);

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
			<Field id="acc-name" label={t('account.profile.name')} error={fields.name}>
				<Input
					id="acc-name"
					bind:value={name}
					required
					maxlength={80}
					autocomplete="name"
					aria-invalid={fields.name ? 'true' : undefined}
				/>
			</Field>
			<Field id="acc-email" label={t('account.profile.email')}>
				<Input id="acc-email" value={user.email} readonly disabled />
			</Field>
			<Field id="acc-tz" label={t('account.profile.tz')} error={fields.tz}>
				<ZoneInput id="acc-tz" invalid={!!fields.tz} bind:value={tz} />
			</Field>
		</div>
		{#if error}<ErrorState {error} compact />{/if}
		<div class="flex items-center gap-3">
			<Button type="submit" disabled={busy || !dirty || !name.trim()}>
				{t('common.save')}
			</Button>
			{#if saved && !dirty}<span role="status" class="text-[0.8125rem] text-success">
					{t('account.saved')}
				</span>{/if}
		</div>
	</form>
</Section>

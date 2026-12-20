<script lang="ts">
	// First workspace for an admin (route 16). The hub makes the creator its owner (S6-OWN-4): /me is
	// reloaded before the workspace opens, or the shell still sees no membership and shows "No access".
	import { goto } from '$app/navigation';
	import { ApiError, api, ws } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { card } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Input } from '#lib/components/ui/input/index.js';

	let name = $state('');
	let slug = $state('');
	let busy = $state(false);
	let fields = $state<Record<string, string>>({});
	let error = $state<unknown>(null);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		fields = {};
		error = null;
		try {
			const body = slug.trim() ? { name, slug: slug.trim() } : { name };
			const created = await api.post<Workspace>('/workspaces', body);
			await auth.load();
			await goto(ws(created.slug));
		} catch (err) {
			fields = fieldErrors(err);
			if (err instanceof ApiError && err.code === 'slug_taken')
				fields = { slug: errorMessage(err) };
			else if (!Object.keys(fields).length) error = err;
		} finally {
			busy = false;
		}
	}
</script>

<form class="{card} grid max-w-[30rem] gap-4 p-5" onsubmit={submit} novalidate>
	<Field id="ws-name" label={t('shell.create.name')} error={fields.name}>
		<Input
			id="ws-name"
			bind:value={name}
			required
			maxlength={80}
			aria-invalid={fields.name ? 'true' : undefined}
		/>
	</Field>
	<Field
		id="ws-slug"
		label={t('shell.create.slug')}
		error={fields.slug}
		help={t('shell.create.slug_help')}
	>
		<Input
			id="ws-slug"
			class="font-mono"
			bind:value={slug}
			maxlength={40}
			aria-invalid={fields.slug ? 'true' : undefined}
		/>
	</Field>
	{#if error}<ErrorState {error} compact />{/if}
	<div>
		<Button size="lg" type="submit" disabled={busy || !name.trim()}>
			{t('shell.create.submit')}
		</Button>
	</div>
</form>

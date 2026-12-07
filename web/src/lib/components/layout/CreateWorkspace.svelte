<script lang="ts">
	// First workspace for an admin (route 16). The creator is not a member yet, so the new workspace
	// opens on the "No access" card with "Add me as a member".
	import { goto } from '$app/navigation';
	import { ApiError, api, ws } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { errorMessage, fieldErrors } from '#lib/components/common/errors.js';
	import { btn, card, fieldError, input, label } from '#lib/components/common/styles.js';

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

<form class="{card} grid max-w-[480px] gap-4 p-5" onsubmit={submit} novalidate>
	<div>
		<label for="ws-name" class={label}>{t('shell.create.name')}</label>
		<input
			id="ws-name"
			class={input}
			bind:value={name}
			required
			maxlength={80}
			aria-invalid={fields.name ? 'true' : undefined}
		/>
		{#if fields.name}<p class={fieldError}>{fields.name}</p>{/if}
	</div>
	<div>
		<label for="ws-slug" class={label}>{t('shell.create.slug')}</label>
		<input
			id="ws-slug"
			class="{input} font-mono"
			bind:value={slug}
			maxlength={40}
			aria-invalid={fields.slug ? 'true' : undefined}
			aria-describedby="ws-slug-help"
		/>
		{#if fields.slug}<p class={fieldError}>{fields.slug}</p>{/if}
		<p id="ws-slug-help" class="mt-1.5 text-xs text-text-tertiary">{t('shell.create.slug_help')}</p>
	</div>
	{#if error}<ErrorState {error} compact />{/if}
	<div>
		<button type="submit" class={btn('primary', 'lg')} disabled={busy || !name.trim()}>
			{t('shell.create.submit')}
		</button>
	</div>
</form>

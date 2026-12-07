<script lang="ts">
	// Create (name, optional slug) or rename (name) a workspace (routes 16-17, S0-WS-2/3).
	import { ApiError, api } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from '#lib/components/settings/Button.svelte';
	import Callout from '#lib/components/settings/Callout.svelte';
	import Field from '#lib/components/settings/Field.svelte';
	import Modal from '#lib/components/settings/Modal.svelte';
	import TextInput from '#lib/components/settings/TextInput.svelte';
	import { errorText, fieldErrors } from '#lib/components/settings/errors.js';
	import { toast } from '#lib/components/settings/toast.svelte.js';

	type Props = { open: boolean; workspace?: Workspace | null; onsaved: (w: Workspace) => void };
	let { open = $bindable(), workspace = null, onsaved }: Props = $props();

	let name = $state('');
	let slug = $state('');
	let errors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);

	$effect(() => {
		if (open) {
			name = workspace?.name ?? '';
			slug = '';
			errors = {};
			message = undefined;
		}
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		errors = {};
		message = undefined;
		try {
			const w = workspace
				? await api.patch<Workspace>(`/workspaces/${encodeURIComponent(workspace.id)}`, {
						name: name.trim()
					})
				: await api.post<Workspace>('/workspaces', {
						name: name.trim(),
						...(slug.trim() ? { slug: slug.trim() } : {})
					});
			toast.success(
				workspace
					? t('admin.ws.renamed', { name: w.name })
					: t('admin.ws.created', { name: w.name })
			);
			onsaved(w);
			open = false;
		} catch (err) {
			errors = fieldErrors(err);
			if (err instanceof ApiError && err.code === 'slug_taken')
				errors = { ...errors, slug: errorText(err) };
			else if (!Object.keys(errors).length) message = errorText(err);
		} finally {
			busy = false;
		}
	}
</script>

<Modal
	bind:open
	title={workspace ? t('admin.ws.rename_title') : t('admin.ws.create_title')}
	description={workspace ? undefined : t('admin.ws.create_text')}
	{busy}
>
	<form id="ws-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		<Field id="ws-name" label={t('admin.ws.name')} error={errors.name}>
			<TextInput id="ws-name" bind:value={name} invalid={!!errors.name} maxlength={80} />
		</Field>
		{#if !workspace}
			<Field
				id="ws-slug"
				label={t('admin.ws.slug')}
				help={t('admin.ws.slug_help')}
				error={errors.slug}
				optional
			>
				<TextInput id="ws-slug" bind:value={slug} invalid={!!errors.slug} mono maxlength={40} />
			</Field>
		{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="ws-form" variant="primary" loading={busy} disabled={!name.trim()}>
			{workspace ? t('common.save') : t('admin.ws.create')}
		</Button>
	{/snippet}
</Modal>

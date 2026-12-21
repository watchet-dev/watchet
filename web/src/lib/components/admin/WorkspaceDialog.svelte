<script lang="ts">
	// Create (name, optional slug) or rename (name) a workspace (routes 16-17, S0-WS-2/3). /me is reloaded
	// after either: the creator becomes the owner (S6-OWN-4), and the shell lists workspaces by their names.
	import { ApiError, api } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';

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

	const dirty = $derived(changed({ name: workspace?.name ?? '', slug: '' }, { name, slug }));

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
			await auth.load();
			toast.success(
				workspace
					? t('admin.ws.renamed', { name: w.name })
					: t('admin.ws.created', { name: w.name })
			);
			onsaved(w);
			open = false;
		} catch (err) {
			errors = fieldErrors(err, 'settings');
			if (err instanceof ApiError && err.code === 'slug_taken')
				errors = { ...errors, slug: errorMessage(err, 'settings') };
			else if (!Object.keys(errors).length) message = errorMessage(err, 'settings');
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
	{dirty}
>
	<form id="ws-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		<Field id="ws-name" label={t('admin.ws.name')} error={errors.name}>
			<Input
				id="ws-name"
				bind:value={name}
				aria-invalid={errors.name ? 'true' : undefined}
				aria-describedby={errors.name ? 'ws-name-error' : undefined}
				maxlength={80}
			/>
		</Field>
		{#if !workspace}
			<Field
				id="ws-slug"
				label={t('admin.ws.slug')}
				help={t('admin.ws.slug_help')}
				error={errors.slug}
				optional
			>
				<Input
					id="ws-slug"
					bind:value={slug}
					aria-invalid={errors.slug ? 'true' : undefined}
					aria-describedby={errors.slug ? 'ws-slug-error' : undefined}
					mono
					maxlength={40}
				/>
			</Field>
		{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="ws-form" loading={busy} disabled={!name.trim()}>
			{workspace ? t('common.save') : t('admin.ws.create')}
		</Button>
	{/snippet}
</Modal>

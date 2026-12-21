<script lang="ts">
	// Creates a group from the bulk bar's "New group…"; the caller moves the selection into it.
	import type { Group } from '#lib/api/types/groups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { createGroup } from './api.js';
	import { loadGroups } from './store.svelte.js';

	type Props = { open: boolean; slug: string; oncreated: (g: Group) => Promise<void> };
	let { open = $bindable(), slug, oncreated }: Props = $props();

	const id = $props.id();
	let name = $state('');
	let error = $state<string>();
	let busy = $state(false);
	const dirty = $derived(changed('', name));

	$effect(() => {
		if (open) {
			name = '';
			error = undefined;
		}
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = undefined;
		try {
			const g = await createGroup(slug, name.trim());
			await loadGroups(slug).catch(() => undefined);
			open = false;
			await oncreated(g);
		} catch (x) {
			error = fieldErrors(x, 'groups').name ?? errorMessage(x, 'groups');
		} finally {
			busy = false;
		}
	}
</script>

<Modal bind:open title={t('groups.new.title')} size="sm" {busy} {dirty}>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		<Field label={t('groups.dialog.new')} id="{id}-name">
			<Input id="{id}-name" bind:value={name} maxlength={60} autocomplete="off" />
		</Field>
		{#if error}<Callout tone="danger">{error}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="{id}-form" loading={busy} disabled={!name.trim()}>
			{t('groups.new.confirm')}
		</Button>
	{/snippet}
</Modal>

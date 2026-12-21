<script lang="ts">
	// A group in the groups dialog: its name (renamed in place), the items per type, and delete.
	import Pencil from '@lucide/svelte/icons/pencil';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Group } from '#lib/api/types/groups.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { renameGroup } from './api.js';
	import { countsText } from './counts.js';
	import { loadGroups } from './store.svelte.js';

	type Props = {
		slug: string;
		group: Group;
		ondelete: (g: Group) => void;
		/** Whether a rename holds unsaved input, so closing the groups dialog asks first. */
		ondirty: (dirty: boolean) => void;
	};
	let { slug, group, ondelete, ondirty }: Props = $props();

	let editing = $state(false);
	let name = $state('');
	let error = $state<string>();
	let busy = $state(false);

	$effect(() => {
		ondirty(editing && changed(group.name, name));
		return () => ondirty(false);
	});

	function edit() {
		name = group.name;
		error = undefined;
		editing = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (name.trim() === group.name) {
			editing = false;
			return;
		}
		busy = true;
		error = undefined;
		try {
			await renameGroup(slug, group.id, name.trim());
			await loadGroups(slug);
			editing = false;
		} catch (x) {
			error = fieldErrors(x, 'groups').name ?? errorMessage(x, 'groups');
		} finally {
			busy = false;
		}
	}
</script>

<li class="flex flex-col gap-1 py-2.5">
	{#if editing}
		<form class="flex items-center gap-2" onsubmit={save}>
			<Input
				bind:value={name}
				maxlength={60}
				aria-label={t('groups.dialog.rename')}
				autocomplete="off"
			/>
			<Button type="submit" size="sm" loading={busy} disabled={!name.trim()}>
				{t('groups.dialog.save')}
			</Button>
			<Button size="sm" variant="ghost" disabled={busy} onclick={() => (editing = false)}>
				{t('common.cancel')}
			</Button>
		</form>
		{#if error}<p class="text-xs text-danger">{error}</p>{/if}
	{:else}
		<div class="flex items-center gap-1">
			<span class="min-w-0 flex-1 truncate text-sm font-semibold">{group.name}</span>
			<Button size="icon-sm" variant="ghost" aria-label={t('groups.dialog.rename')} onclick={edit}>
				<Pencil />
			</Button>
			<Button
				size="icon-sm"
				variant="ghost"
				aria-label={t('groups.dialog.delete')}
				onclick={() => ondelete(group)}
			>
				<Trash2 />
			</Button>
		</div>
		<span class="text-xs text-text-tertiary tabular-nums">
			{countsText(group.counts)}
		</span>
	{/if}
</li>

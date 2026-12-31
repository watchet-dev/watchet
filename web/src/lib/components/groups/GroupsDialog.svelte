<script lang="ts">
	// The groups dialog (S17-UI-2): the workspace's groups with their items per type; create, rename
	// and delete. Deleting asks first and says how many items are left without a group.
	import { SvelteSet } from 'svelte/reactivity';
	import type { Group } from '#lib/api/types/groups.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import StoppedReports from '#lib/components/reports/StoppedReports.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { createGroup, deleteGroup } from './api.js';
	import GroupRow from './GroupRow.svelte';
	import { sortGroups } from './sections.js';
	import { loadGroups } from './store.svelte.js';

	type Props = {
		open: boolean;
		slug: string;
		groups: Group[];
		/** Why the groups were never read; without them "No groups yet" would be a guess. */
		failure?: unknown;
		onretry?: () => void;
		onchanged: () => void;
	};
	let { open = $bindable(), slug, groups, failure = null, onretry, onchanged }: Props = $props();

	let name = $state('');
	let error = $state<string>();
	let busy = $state(false);
	let del = $state<Group | null>(null);
	let delOpen = $state(false);
	// Groups whose name is being changed in place and differs from the saved one.
	const renaming = new SvelteSet<string>();
	const dirty = $derived(changed('', name) || renaming.size > 0);
	const left = $derived(del ? Object.values(del.counts).reduce((a, b) => a + b, 0) : 0);

	// The dialog stays mounted: "Close" in the question must drop a typed name.
	$effect(() => {
		if (open) {
			name = '';
			error = undefined;
		}
	});

	async function add(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = undefined;
		try {
			await createGroup(slug, name.trim());
			await loadGroups(slug);
			name = '';
		} catch (x) {
			error = fieldErrors(x, 'groups').name ?? errorMessage(x, 'groups');
		} finally {
			busy = false;
		}
	}

	async function remove() {
		if (!del) return;
		await deleteGroup(slug, del.id);
		await loadGroups(slug);
		onchanged();
	}
</script>

<Modal
	bind:open
	title={t('groups.dialog.title')}
	description={t('groups.dialog.text')}
	size="lg"
	{dirty}
>
	<form class="flex items-start gap-2" onsubmit={add}>
		<Field label={t('groups.dialog.new')} {error} class="flex-1">
			{#snippet children(id)}
				<Input {id} bind:value={name} maxlength={60} autocomplete="off" aria-invalid={!!error} />
			{/snippet}
		</Field>
		<Button type="submit" class="mt-6" loading={busy} disabled={!name.trim()}>
			{t('groups.dialog.add')}
		</Button>
	</form>
	{#if failure}
		<ErrorState class="mt-4" error={failure} {onretry} />
	{:else if groups.length === 0}
		<p class="py-6 text-center text-sm text-text-tertiary">{t('groups.dialog.empty')}</p>
	{:else}
		<ul class="mt-3 max-h-[50vh] divide-y divide-border-subtle overflow-y-auto">
			{#each sortGroups(groups) as g (g.id)}
				<GroupRow
					{slug}
					group={g}
					ondirty={(d: boolean) => (d ? renaming.add(g.id) : renaming.delete(g.id))}
					ondelete={(x: Group) => {
						del = x;
						delOpen = true;
					}}
				/>
			{/each}
		</ul>
	{/if}
</Modal>

<ConfirmDialog
	scope="groups"
	bind:open={delOpen}
	title={t('groups.delete.title', { name: del?.name ?? '' })}
	description={left ? tn('groups.delete.text', left) : t('groups.delete.none')}
	confirmLabel={t('groups.delete.confirm')}
	onconfirm={remove}
>
	<StoppedReports {slug} group={del?.id} />
</ConfirmDialog>

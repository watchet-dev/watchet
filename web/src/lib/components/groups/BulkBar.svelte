<script lang="ts">
	// The bar over a list's selection (S17-UI-3): the count, Clear and the type's actions. It sticks
	// to the bottom of the page, so it stays in reach in a long list.
	import Bell from '@lucide/svelte/icons/bell';
	import BellOff from '@lucide/svelte/icons/bell-off';
	import FolderInput from '@lucide/svelte/icons/folder-input';
	import Pause from '@lucide/svelte/icons/pause';
	import Play from '@lucide/svelte/icons/play';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { BulkKind, Group } from '#lib/api/types/groups.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import StoppedReports from '#lib/components/reports/StoppedReports.svelte';
	import { MUTE_OPTIONS } from '#lib/components/common/mute.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import type { BulkArgs } from './api.js';
	import { sortGroups } from './sections.js';

	type Props = {
		slug: string;
		/** The selected items. */
		ids: string[];
		kind: BulkKind;
		count: number;
		groups: Group[];
		/** Offers "New group…" in the move menu, which needs groups.manage. */
		canCreate: boolean;
		/** 'new' asks the caller to make a group first. */
		onrun: (a: BulkArgs | 'new') => Promise<void>;
		onclear: () => void;
	};
	let { slug, ids, kind, count, groups, canCreate, onrun, onclear }: Props = $props();

	let running = $state(false);
	let delOpen = $state(false);
	// Servers cannot be paused or deleted from here; SSL pause is the certificate check's switch.
	const pausable = $derived(kind !== 'servers');
	const ssl = $derived(kind === 'ssl');

	async function run(a: BulkArgs | 'new') {
		running = true;
		try {
			await onrun(a);
		} finally {
			running = false;
		}
	}
</script>

{#snippet menu(label: string, icon: typeof Bell)}
	<DropdownMenu.Trigger disabled={running}>
		{#snippet child({ props })}
			{@const Icon = icon}
			<Button {...props} variant="outline" size="sm"><Icon />{label}</Button>
		{/snippet}
	</DropdownMenu.Trigger>
{/snippet}

<div
	role="toolbar"
	aria-label={t('groups.bar.label')}
	class="sticky bottom-4 z-20 flex flex-wrap items-center gap-2 rounded-xl border border-border-default bg-surface px-4 py-2.5 shadow-lg"
>
	<span class="mr-1 text-sm font-semibold tabular-nums">{tn('groups.bar.selected', count)}</span>
	<Button variant="ghost" size="sm" disabled={running} onclick={onclear}>
		{t('groups.bar.clear')}
	</Button>
	<span class="mx-1 h-5 w-px bg-border-subtle"></span>
	<DropdownMenu.Root>
		{@render menu(t('groups.bar.move'), FolderInput)}
		<DropdownMenu.Content align="start" class="max-h-72 min-w-48 overflow-y-auto">
			{#each sortGroups(groups) as g (g.id)}
				<DropdownMenu.Item onSelect={() => run({ action: 'move', group_id: g.id })}>
					{g.name}
				</DropdownMenu.Item>
			{/each}
			{#if groups.length}<DropdownMenu.Separator />{/if}
			<DropdownMenu.Item onSelect={() => run({ action: 'move', group_id: null })}>
				{t('groups.bar.move_none')}
			</DropdownMenu.Item>
			{#if canCreate}
				<DropdownMenu.Item onSelect={() => run('new')}>
					{t('groups.bar.move_new')}
				</DropdownMenu.Item>
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
	{#if pausable}
		<Button variant="outline" size="sm" disabled={running} onclick={() => run({ action: 'pause' })}>
			<Pause />{t(ssl ? 'groups.bar.ssl_pause' : 'groups.bar.pause')}
		</Button>
		<Button
			variant="outline"
			size="sm"
			disabled={running}
			onclick={() => run({ action: 'resume' })}
		>
			<Play />{t(ssl ? 'groups.bar.ssl_resume' : 'groups.bar.resume')}
		</Button>
	{/if}
	<DropdownMenu.Root>
		{@render menu(t('groups.bar.mute'), BellOff)}
		<DropdownMenu.Content align="start" class="min-w-44">
			{#each MUTE_OPTIONS as o (o.key)}
				<DropdownMenu.Item
					onSelect={() => run({ action: 'mute', muted_until_ms: Date.now() + o.ms })}
				>
					{t(`common.mute.for_${o.key}`)}
				</DropdownMenu.Item>
			{/each}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
	<Button variant="outline" size="sm" disabled={running} onclick={() => run({ action: 'unmute' })}>
		<Bell />{t('groups.bar.unmute')}
	</Button>
	{#if pausable}
		<Button variant="destructive" size="sm" disabled={running} onclick={() => (delOpen = true)}>
			<Trash2 />{t('groups.bar.delete')}
		</Button>
	{/if}
</div>

<ConfirmDialog
	scope="groups"
	bind:open={delOpen}
	title={tn('groups.bulk.delete.title', count)}
	description={t('groups.bulk.delete.text')}
	confirmLabel={t('groups.bulk.delete.confirm')}
	onconfirm={() => onrun({ action: 'delete' })}
>
	{#if kind === 'sites'}<StoppedReports {slug} sites={ids} />{/if}
</ConfirmDialog>

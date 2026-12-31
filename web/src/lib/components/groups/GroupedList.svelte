<script lang="ts" module>
	export type ListCfg<T> = {
		kind: BulkKind;
		slug: string;
		/** The item's name in the failure report. */
		label: (x: T) => string;
		/** false for an item that is never selected (an automatic SSL target). */
		selectable?: (x: T) => boolean;
	};
</script>

<script lang="ts" generics="T extends { id: string; group_id: string | null }">
	// The body of the sites, SSL, servers and heartbeats lists (S17-UI-1..3): the group filter, a
	// section per group (none without groups), selection and the bulk bar. The page passes the items
	// that already match its own search and filters, and renders one table per section.
	import type { Snippet } from 'svelte';
	import type { Group } from '#lib/api/types/groups.js';
	import type { BulkKind } from '#lib/api/types/groups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { sendBulk, type BulkArgs } from './api.js';
	import { summarize } from './bulk.js';
	import BulkBar from './BulkBar.svelte';
	import GroupFilter from './GroupFilter.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import GroupsDialog from './GroupsDialog.svelte';
	import GroupSection from './GroupSection.svelte';
	import NewGroupDialog from './NewGroupDialog.svelte';
	import { reportBulk } from './report.js';
	import SelectBox from './SelectBox.svelte';
	import { boxState, emptyIds, prune, setMany, toggleOne, type SelectCtx } from './selection.js';
	import { buildSections, openItems } from './sections.js';
	import { loadGroups } from './store.svelte.js';
	import { useGroups } from './useGroups.svelte.js';
	import { loadCollapsed, saveCollapsed } from './storage.js';

	type Props = {
		cfg: ListCfg<T>;
		items: T[];
		onrefresh: () => Promise<void> | void;
		children: Snippet<[T[], SelectCtx | undefined]>;
	};
	let { cfg, items, onrefresh, children }: Props = $props();

	const slug = $derived(cfg.slug);
	const gs = useGroups(
		() => slug,
		() => cfg.kind
	);
	const canSelect = $derived(gs.canSelect);
	const canManage = $derived(gs.canManage);
	const groups = $derived(gs.groups);
	const filter = $derived(gs.filter);
	const sections = $derived(buildSections(items, groups, filter));
	const ok = (x: T) => cfg.selectable?.(x) ?? true;
	const idsOf = (xs: T[]) => xs.filter(ok).map((x) => x.id);
	const shownIds = $derived(sections.flatMap((s) => idsOf(s.items)));

	let collapsed: ReadonlySet<string> = $derived(loadCollapsed(localStorage, slug, cfg.kind));
	function toggleSection(key: string) {
		const next = toggleOne(collapsed, key);
		collapsed = next;
		saveCollapsed(localStorage, slug, cfg.kind, next);
	}
	// The list's box leaves collapsed sections alone (S17-UI-3).
	const openIds = $derived(idsOf(openItems(sections, collapsed, groups.length > 0)));

	// Only what is still shown stays selected: after a refresh, a new filter or another workspace.
	let picked = $state(emptyIds());
	const selected = $derived(prune(picked, shownIds));
	const ctx: SelectCtx = {
		has: (id) => selected.has(id),
		toggle: (id) => (picked = toggleOne(selected, id))
	};

	let manageOpen = $state(false);
	let newOpen = $state(false);

	async function run(a: BulkArgs | 'new') {
		if (a === 'new') {
			newOpen = true;
			return;
		}
		const names = new Map(items.map((x) => [x.id, cfg.label(x)]));
		const sum = summarize(await sendBulk(slug, cfg.kind, [...selected], a));
		reportBulk(sum, (id) => names.get(id) ?? id);
		picked = new Set(sum.failed.map((f) => f.id));
		await Promise.all([onrefresh(), loadGroups(slug).catch(() => undefined)]);
	}
</script>

<div class="flex flex-col gap-4">
	{#if gs.failure}<ErrorState error={gs.failure} onretry={() => void gs.retry()} compact />{/if}
	{#if canSelect || groups.length || canManage}
		<div class="flex items-center gap-3">
			{#if canSelect}
				<SelectBox
					state={boxState(selected, openIds)}
					label={t('groups.select.all')}
					onchange={(on: boolean) => (picked = setMany(selected, openIds, on))}
				/>
			{/if}
			<GroupFilter
				{groups}
				value={filter}
				{canManage}
				onchange={gs.setFilter}
				onmanage={() => (manageOpen = true)}
			/>
		</div>
	{/if}
	{#each sections as s (s.key)}
		{#if groups.length}
			{@const ids = idsOf(s.items)}
			<GroupSection
				title={s.group?.name ?? t('groups.section.none')}
				count={s.items.length}
				collapsed={collapsed.has(s.key)}
				box={canSelect && ids.length ? boxState(selected, ids) : null}
				ontoggle={() => toggleSection(s.key)}
				onselect={(on: boolean) => (picked = setMany(selected, ids, on))}
			>
				{@render children(s.items, canSelect ? ctx : undefined)}
			</GroupSection>
		{:else}
			{@render children(s.items, canSelect ? ctx : undefined)}
		{/if}
	{:else}
		<p class="py-10 text-center text-sm text-text-tertiary">{t('groups.no_match')}</p>
	{/each}
	{#if selected.size}
		<BulkBar
			{slug}
			ids={[...selected]}
			kind={cfg.kind}
			count={selected.size}
			{groups}
			canCreate={canManage}
			onrun={run}
			onclear={() => (picked = emptyIds())}
		/>
	{/if}
</div>

{#if canManage}
	<GroupsDialog
		bind:open={manageOpen}
		{slug}
		{groups}
		failure={gs.failure}
		onretry={() => void gs.retry()}
		onchanged={() => void onrefresh()}
	/>
{/if}
{#if canSelect && canManage}
	<NewGroupDialog
		bind:open={newOpen}
		{slug}
		oncreated={(g: Group) => run({ action: 'move', group_id: g.id })}
	/>
{/if}

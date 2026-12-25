<script lang="ts">
	// What a window covers: the whole workspace, or groups, sites, servers and heartbeats picked from a
	// list that is read when "Chosen objects" is first shown.
	import { all as readAll, ws } from '#lib/api/http.js';
	import type { WindowObject, WindowObjectType } from '#lib/api/types/maintenance.js';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { listGroups } from '#lib/components/groups/api.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Named = { id: string; name: string };
	type Props = { slug: string; all: boolean; items: WindowObject[]; error?: string };
	let { slug, all = $bindable(), items = $bindable(), error }: Props = $props();

	const TYPES: WindowObjectType[] = ['group', 'site', 'server', 'heartbeat'];
	const sources: Record<WindowObjectType, () => Promise<Named[]>> = {
		group: () => listGroups(slug),
		site: () => readAll<Named>(ws(slug, '/sites')),
		server: () => readAll<Named>(ws(slug, '/servers')),
		heartbeat: () => readAll<Named>(ws(slug, '/heartbeats'))
	};
	let options = $state.raw<WindowObject[] | null>(null);
	let failed = $state<unknown>(null);
	let query = $state('');

	async function load() {
		try {
			const lists = await Promise.all(
				TYPES.map(async (type) =>
					(await sources[type]()).map(({ id, name }): WindowObject => ({ type, id, name }))
				)
			);
			options = lists.flat();
		} catch (e) {
			failed = e;
		}
	}
	// Also reads again after a retry, which clears the failure.
	$effect(() => {
		if (!all && !options && !failed) void load();
	});

	const shown = $derived(
		(options ?? []).filter((o) => (o.name ?? '').toLowerCase().includes(query.trim().toLowerCase()))
	);
	const same = (a: WindowObject, b: WindowObject) => a.type === b.type && a.id === b.id;
	const picked = (o: WindowObject) => items.some((x) => same(x, o));
	function toggle(o: WindowObject, on: boolean) {
		items = on ? [...items, o] : items.filter((x) => !same(x, o));
	}
</script>

<Field label={t('maintenance.form.covers')} {error}>
	<Segmented
		label={t('maintenance.form.covers')}
		items={[
			{ id: 'all', label: t('maintenance.form.all') },
			{ id: 'chosen', label: t('maintenance.form.chosen'), count: items.length || null }
		]}
		bind:value={() => (all ? 'all' : 'chosen'), (v) => (all = v === 'all')}
	/>
</Field>
{#if !all}
	{#if failed}
		<ErrorState error={failed} onretry={() => (failed = null)} />
	{:else if !options}
		<Skeleton class="h-40" />
	{:else}
		<!-- Enter in a search must not send the form around it. -->
		<Input
			type="search"
			aria-label={t('maintenance.form.search')}
			placeholder={t('maintenance.form.search')}
			bind:value={query}
			onkeydown={(e: KeyboardEvent) => e.key === 'Enter' && e.preventDefault()}
		/>
		<div class="max-h-72 overflow-y-auto rounded-md border border-border px-3 py-2">
			{#each TYPES as type (type)}
				{@const rows = shown.filter((o) => o.type === type)}
				{#if rows.length}
					<p class="pt-2 pb-1 text-xs text-text-tertiary">{t(`maintenance.form.type.${type}`)}</p>
					<div class="flex flex-col gap-1.5 pb-1">
						{#each rows as o (o.id)}
							<CheckboxField
								label={o.name ?? o.id}
								bind:checked={() => picked(o), (on) => toggle(o, on)}
							/>
						{/each}
					</div>
				{/if}
			{/each}
			{#if !shown.length}
				<p class="py-2 text-sm text-text-tertiary">{t('maintenance.form.no_match')}</p>
			{/if}
		</div>
	{/if}
{/if}

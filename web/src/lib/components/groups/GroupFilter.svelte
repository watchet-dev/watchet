<script lang="ts">
	// The group filter of a list (all, one group, no group) and the button that opens the groups
	// dialog for members who may manage groups. Without groups only the button shows.
	import Folders from '@lucide/svelte/icons/folders';
	import type { Group } from '#lib/api/types/groups.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { sortGroups, type GroupFilter } from './sections.js';

	type Props = {
		groups: Group[];
		value: GroupFilter;
		canManage: boolean;
		onchange: (v: GroupFilter) => void;
		onmanage: () => void;
	};
	let { groups, value, canManage, onchange, onmanage }: Props = $props();

	const options = $derived([
		{ value: 'all', label: t('groups.filter.all') },
		...sortGroups(groups).map((g) => ({ value: g.id, label: g.name })),
		{ value: 'none', label: t('groups.filter.none') }
	]);
</script>

{#if groups.length}
	<SelectInput class="w-48" aria-label={t('groups.filter.label')} {options} {value} {onchange} />
{/if}
{#if canManage}
	<Button variant="outline" onclick={onmanage}><Folders />{t('groups.manage')}</Button>
{/if}

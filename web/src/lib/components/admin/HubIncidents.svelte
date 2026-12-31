<script lang="ts">
	// Incidents of the hub itself (GET /hub/incidents): newest first, open ones by default, "Show more"
	// for older pages. The hub_health incident links to /admin/system, where this list sits.
	import type { Incident } from '#lib/api/types/notifications.js';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import IncidentTable from '#lib/components/incidents/IncidentTable.svelte';
	import { alertsPath } from '#lib/components/notifications/scope.js';
	import { t } from '#lib/i18n/index.svelte.js';

	let stateFilter = $state('open');

	// The filter comes from a fixed option list, so it needs no encoding.
	const list = new Paged<Incident>(
		() => alertsPath(null, '/incidents') + (stateFilter === 'all' ? '' : `?state=${stateFilter}`),
		50,
		true
	);
	$effect(() => {
		void stateFilter;
		return list.watch((x) => x.id, 15_000);
	});

	const states = $derived([
		{ id: 'open', label: t('incidents.state.open') },
		{ id: 'resolved', label: t('incidents.state.resolved') },
		{ id: 'all', label: t('incidents.state.all') }
	]);
</script>

<div class="mb-3 flex items-center justify-between gap-4">
	<h2 class="text-base font-semibold tracking-[-0.01em]">{t('admin.sys.incidents')}</h2>
	<Segmented items={states} bind:value={stateFilter} label={t('incidents.filter.state')} />
</div>

<IncidentTable
	slug={null}
	{list}
	canWrite
	empty={stateFilter === 'open' ? t('admin.sys.incidents_none') : t('incidents.empty')}
/>

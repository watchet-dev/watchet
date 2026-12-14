<script lang="ts">
	// Incidents of the workspace (stage-1 route 55): newest first, filtered by state and source type,
	// "Show more" for older pages; a developer acknowledges open ones (route 57).
	import { page } from '$app/state';
	import { ws } from '#lib/api/http.js';
	import type { Incident } from '#lib/api/types/notifications.js';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import IncidentTable from '#lib/components/incidents/IncidentTable.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	const SOURCES = [
		'site',
		'ssl',
		'server',
		'error_project',
		'backup_job',
		'backup_repo',
		'workspace'
	];

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.isDeveloper(slug));
	let stateFilter = $state('open');
	let source = $state('');

	const list = new Paged<Incident>(() => {
		// Both values come from fixed option lists, so they need no encoding.
		const q = [
			stateFilter !== 'all' ? `state=${stateFilter}` : '',
			source ? `source_type=${source}` : ''
		].filter(Boolean);
		return ws(slug, '/incidents') + (q.length ? `?${q.join('&')}` : '');
	}, 50);
	$effect(() => {
		// Reload page one whenever the workspace or a filter changes.
		void [slug, stateFilter, source];
		void list.reload();
		return list.stop;
	});

	const states = $derived([
		{ id: 'open', label: t('incidents.state.open') },
		{ id: 'resolved', label: t('incidents.state.resolved') },
		{ id: 'all', label: t('incidents.state.all') }
	]);
	const sources = $derived([
		{ value: '', label: t('incidents.source.all') },
		...SOURCES.map((s) => ({ value: s, label: t(`incidents.source.${s}`) }))
	]);
</script>

<div class="mx-auto max-w-[90rem]">
	<PageHeader title={t('nav.incidents')} subtitle={t('incidents.intro')} />

	<div class="mb-4 flex flex-wrap items-center gap-3">
		<Segmented items={states} bind:value={stateFilter} label={t('incidents.filter.state')} />
		<SelectInput
			class="w-52"
			options={sources}
			bind:value={source}
			aria-label={t('incidents.filter.source')}
		/>
	</div>

	<IncidentTable {slug} {list} {canWrite} empty={t('incidents.empty')} />
</div>

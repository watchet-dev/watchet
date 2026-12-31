<script lang="ts">
	// Incidents of the workspace (stage-1 route 55): newest first, filtered by state, source type, one
	// object of that type and kind (S1-API-6), "Show more" for older pages; a developer acknowledges
	// open ones (route 57).
	import { page } from '$app/state';
	import type { Incident } from '#lib/api/types/notifications.js';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import IncidentTable from '#lib/components/incidents/IncidentTable.svelte';
	import {
		INCIDENT_SOURCES,
		incidentKinds,
		incidentsPath,
		keepKind
	} from '#lib/components/incidents/filters.js';
	import { kindLabel } from '#lib/components/notifications/kinds.js';
	import { canTarget, Targets } from '#lib/components/notifications/targets.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.isDeveloper(slug));
	let stateFilter = $state('open');
	let source = $state('');
	let sourceId = $state('');
	let kind = $state('');

	const targets = $derived(new Targets(slug));
	$effect(() => {
		// The object list of a source type is read once, when that type is first picked; a failure
		// leaves only "All objects" and the next pick of the type retries.
		if (source) targets.load(source).catch((e: unknown) => toast.error(errorMessage(e)));
	});

	const list = new Paged<Incident>(
		() => incidentsPath(slug, { state: stateFilter, source, sourceId, kind }),
		50,
		true
	);
	$effect(() => {
		// Page one anew whenever the workspace or a filter changes, then a refresh every 15 s.
		void [slug, stateFilter, source, sourceId, kind];
		return list.watch((x) => x.id, 15_000);
	});

	function handleSource() {
		sourceId = '';
		kind = keepKind(kind, source);
	}

	const states = $derived([
		{ id: 'open', label: t('incidents.state.open') },
		{ id: 'resolved', label: t('incidents.state.resolved') },
		{ id: 'all', label: t('incidents.state.all') }
	]);
	const sources = $derived([
		{ value: '', label: t('incidents.source.all') },
		...INCIDENT_SOURCES.map((s) => ({ value: s, label: t(`incidents.source.${s}`) }))
	]);
	const objects = $derived([
		{ value: '', label: t('incidents.filter.all_objects') },
		...(targets.lists[source] ?? []).map((x) => ({ value: x.id, label: x.label }))
	]);
	const kinds = $derived([
		{ value: '', label: t('incidents.filter.all_kinds') },
		...incidentKinds(source).map((k) => ({ value: k, label: kindLabel(k) }))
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
			onchange={handleSource}
			aria-label={t('incidents.filter.source')}
		/>
		{#if source && canTarget(source)}
			<SelectInput
				class="w-56"
				options={objects}
				bind:value={sourceId}
				aria-label={t('incidents.filter.object')}
			/>
		{/if}
		<SelectInput
			class="w-56"
			options={kinds}
			bind:value={kind}
			aria-label={t('incidents.filter.kind')}
		/>
	</div>

	<IncidentTable {slug} {list} {canWrite} empty={t('incidents.empty')} />
</div>

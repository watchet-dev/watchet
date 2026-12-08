<script lang="ts">
	// Incidents of the workspace (stage-1 route 55): newest first, filtered by state and source type,
	// "Show more" for older pages; a developer acknowledges open ones (route 57).
	import { page } from '$app/state';
	import { ws } from '#lib/api/http.js';
	import type { Incident } from '#lib/api/types/notifications.js';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import NativeSelect from '#lib/components/common/NativeSelect.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import IncidentRow from '#lib/components/incidents/IncidentRow.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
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
	const canWrite = $derived(auth.role(slug) === 'developer');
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

	let now = $state(Date.now());
	$effect(() => {
		const timer = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(timer);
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

<div class="mx-auto max-w-[1440px]">
	<PageHeader title={t('nav.incidents')} subtitle={t('incidents.intro')} />

	<div class="mb-4 flex flex-wrap items-center gap-3">
		<Segmented items={states} bind:value={stateFilter} label={t('incidents.filter.state')} />
		<NativeSelect
			class="w-52"
			options={sources}
			bind:value={source}
			aria-label={t('incidents.filter.source')}
		/>
	</div>

	{#if list.error && list.items.length === 0}
		<ErrorState error={list.error} onretry={list.reload} />
	{:else if list.loading && list.items.length === 0}
		<Skeleton class="h-40 rounded-xl" />
	{:else if list.items.length === 0}
		<Card.Root><EmptyState title={t('incidents.empty')} /></Card.Root>
	{:else}
		<Card.Root class="py-0">
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head class="w-28">{t('incidents.col.state')}</Table.Head>
						<Table.Head class="w-[30%]">{t('incidents.col.source')}</Table.Head>
						<Table.Head>{t('incidents.col.reason')}</Table.Head>
						<Table.Head class="w-44">{t('incidents.col.started')}</Table.Head>
						<Table.Head class="w-28 text-right">{t('incidents.col.duration')}</Table.Head>
						<Table.Head class="w-36 text-right">{t('incidents.col.ack')}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each list.items as x (x.id)}
						<IncidentRow {slug} incident={x} {canWrite} {now} onacked={list.reload} />
					{/each}
				</Table.Body>
			</Table.Root>
		</Card.Root>
		{#if list.more}
			<div class="mt-4 flex justify-center">
				<Button variant="outline" loading={list.loading} onclick={list.loadMore}>
					{t('incidents.more')}
				</Button>
			</div>
		{/if}
	{/if}
</div>

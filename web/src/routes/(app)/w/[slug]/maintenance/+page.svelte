<script lang="ts">
	// /w/[slug]/maintenance (S20-UI-1): running, planned and past windows, read again every 15 s.
	// Only holders of maintenance.manage get the buttons.
	import { page } from '$app/state';
	import CalendarClock from '@lucide/svelte/icons/calendar-clock';
	import Play from '@lucide/svelte/icons/play';
	import Plus from '@lucide/svelte/icons/plus';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { MaintenanceRun, MaintenanceWindow } from '#lib/api/types/maintenance.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { maintenanceActions } from '#lib/components/maintenance/api.js';
	import PastCard from '#lib/components/maintenance/PastCard.svelte';
	import PlannedCard from '#lib/components/maintenance/PlannedCard.svelte';
	import RunningCard from '#lib/components/maintenance/RunningCard.svelte';
	import StartSheet from '#lib/components/maintenance/StartSheet.svelte';
	import WindowSheet from '#lib/components/maintenance/WindowSheet.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'maintenance.manage'));
	const act = $derived(maintenanceActions(slug));
	const res = poll((signal) => act.overview(signal), 15_000);
	$effect(() => res.start());

	// A window under way with nothing ahead is in "Running now" only.
	const windows = $derived((res.data?.items ?? []).filter((w) => w.next_start_ms != null));
	const running = $derived(res.data?.running ?? []);
	// Changes when a run starts or ends, so the past list is read again.
	const rev = $derived(running.map((r) => r.id).join(' '));

	let formOpen = $state(false);
	let startOpen = $state(false);
	let edited = $state.raw<MaintenanceWindow | null>(null);
	let ending = $state.raw<MaintenanceRun | null>(null);
	let deleting = $state.raw<MaintenanceWindow | null>(null);

	function handleForm(w: MaintenanceWindow | null) {
		edited = w;
		formOpen = true;
	}
	function handleSaved(wasEdit: boolean) {
		toast.success(t(wasEdit ? 'maintenance.toast.saved' : 'maintenance.toast.created'));
		void res.refresh();
	}
	function handleStarted() {
		toast.success(t('maintenance.toast.started'));
		void res.refresh();
	}
	async function handleEnd() {
		if (!ending) return;
		await act.end(ending.id);
		toast.success(t('maintenance.toast.ended'));
		void res.refresh();
	}
	async function handleDelete() {
		if (!deleting) return;
		await act.remove(deleting.id);
		toast.success(t('maintenance.toast.deleted'));
		void res.refresh();
	}
</script>

{#snippet buttons()}
	{#if canWrite}
		<Button variant="outline" onclick={() => (startOpen = true)}>
			<Play />{t('maintenance.start')}
		</Button>
		<Button onclick={() => handleForm(null)}><Plus />{t('maintenance.add')}</Button>
	{/if}
{/snippet}

<PageHeader title={t('maintenance.title')} subtitle={t('maintenance.subtitle')} actions={buttons} />

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<div class="flex flex-col gap-2">
		{#each [0, 1, 2, 3] as i (i)}<Skeleton class="h-12" />{/each}
	</div>
{:else}
	<div class="flex flex-col gap-5">
		{#if res.error}<ErrorState error={res.error} onretry={res.refresh} />{/if}
		{#if running.length}
			<RunningCard runs={running} {canWrite} onend={(r: MaintenanceRun) => (ending = r)} />
		{/if}
		{#if windows.length}
			<PlannedCard
				{windows}
				{canWrite}
				onedit={handleForm}
				ondelete={(w: MaintenanceWindow) => (deleting = w)}
			/>
		{:else if !running.length}
			<EmptyState
				icon={CalendarClock}
				title={t('maintenance.empty.title')}
				text={t('maintenance.empty.text')}
			/>
		{/if}
		{#key slug}<PastCard {slug} {rev} />{/key}
	</div>
{/if}

{#if canWrite}
	<WindowSheet bind:open={formOpen} {slug} window={edited} onsaved={handleSaved} />
	<StartSheet bind:open={startOpen} {slug} onstarted={handleStarted} />
	<ConfirmDialog
		scope="maintenance"
		bind:open={() => ending != null, (v) => (ending = v ? ending : null)}
		title={t('maintenance.end.title')}
		description={t('maintenance.end.text')}
		confirmLabel={t('maintenance.end')}
		tone="primary"
		onconfirm={handleEnd}
	/>
	<ConfirmDialog
		scope="maintenance"
		bind:open={() => deleting != null, (v) => (deleting = v ? deleting : null)}
		title={t('maintenance.delete.title')}
		description={t('maintenance.delete.text')}
		confirmLabel={t('maintenance.delete')}
		onconfirm={handleDelete}
	/>
{/if}

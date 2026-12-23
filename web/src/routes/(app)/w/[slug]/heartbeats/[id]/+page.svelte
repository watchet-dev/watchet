<script lang="ts">
	// /w/[slug]/heartbeats/[id] (S10-UI-1). The heartbeat is read again every 5 s; incidents and pings
	// poll in their own cards. Only holders of heartbeats.manage get the ping URL and the actions.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import IncidentsCard from '#lib/components/sites/IncidentsCard.svelte';
	import HeartbeatActions from '#lib/components/heartbeats/HeartbeatActions.svelte';
	import HeartbeatBanners from '#lib/components/heartbeats/HeartbeatBanners.svelte';
	import HeartbeatHeader from '#lib/components/heartbeats/HeartbeatHeader.svelte';
	import HeartbeatSheet from '#lib/components/heartbeats/HeartbeatSheet.svelte';
	import HeartbeatStats from '#lib/components/heartbeats/HeartbeatStats.svelte';
	import PingsCard from '#lib/components/heartbeats/PingsCard.svelte';
	import PingUrlCard from '#lib/components/heartbeats/PingUrlCard.svelte';
	import { heartbeatActions, type HeartbeatAction } from '#lib/components/heartbeats/api.js';
	import MaintenanceChip from '#lib/components/maintenance/MaintenanceChip.svelte';
	import { errorMessage } from '#lib/utils/errors.js';

	const slug = $derived(page.params.slug ?? '');
	const id = $derived(page.params.id ?? '');
	const canWrite = $derived(auth.can(slug, 'heartbeats.manage'));
	const act = $derived(heartbeatActions(slug));
	const back = $derived(ws(slug, '/heartbeats'));

	const res = poll((signal) => act.get(id, signal), 5_000);
	$effect(() => res.start());
	const hb = $derived(res.data?.id === id ? res.data : undefined);

	let busy = $state<HeartbeatAction | 'mute' | null>(null);
	let notice = $state<ApiError | null>(null);
	let sheetOpen = $state(false);
	let delOpen = $state(false);

	async function run(kind: HeartbeatAction | 'mute', fn: () => Promise<unknown>) {
		busy = kind;
		notice = null;
		try {
			await fn();
			await res.refresh();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			notice = e;
		} finally {
			busy = null;
		}
	}

	function handleAction(a: HeartbeatAction) {
		if (a === 'edit') sheetOpen = true;
		else if (a === 'delete') delOpen = true;
		else if (a === 'pause') void run(a, () => act.pause(id));
		else void run(a, () => act.resume(id));
	}

	async function handleRegenerate(token: string) {
		await act.regenerate(id, token);
		await res.refresh();
	}

	async function handleDelete() {
		await act.remove(id);
		await goto(back);
	}
</script>

<svelte:head>
	{#if hb}<title>{hb.name} · Watchet</title>{/if}
</svelte:head>

{#if res.error && !hb}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !hb}
	<Skeleton class="mb-6 h-14 w-1/2" />
	<div class="grid grid-cols-4 gap-4">
		{#each [0, 1, 2, 3] as i (i)}<Skeleton class="h-[5.625rem] rounded-xl" />{/each}
	</div>
{:else}
	<HeartbeatHeader heartbeat={hb} {back}>
		{#snippet badge()}<MaintenanceChip {slug} type="heartbeat" {id} />{/snippet}
		{#snippet actions()}
			{#if canWrite && hb}
				<HeartbeatActions
					heartbeat={hb}
					{busy}
					onaction={handleAction}
					onmute={(until: number | null) => void run('mute', () => act.mute(id, until))}
				/>
			{/if}
		{/snippet}
	</HeartbeatHeader>

	<div class="flex flex-col gap-5">
		{#if notice}
			<Alert.Root variant="destructive">
				<CircleAlert />
				<Alert.Description>{errorMessage(notice, 'heartbeats')}</Alert.Description>
				<Alert.Action>
					<Button variant="ghost" size="sm" onclick={() => (notice = null)}>
						{t('heartbeats.dismiss')}
					</Button>
				</Alert.Action>
			</Alert.Root>
		{/if}
		<HeartbeatBanners heartbeat={hb} />
		<HeartbeatStats heartbeat={hb} />
		{#if hb.ping_url}
			<PingUrlCard {id} name={hb.name} url={hb.ping_url} onregenerate={handleRegenerate} />
		{/if}
		{#key id}
			<IncidentsCard {slug} {id} source="heartbeat" canWrite={auth.isDeveloper(slug)} />
			<PingsCard {slug} {id} />
		{/key}
	</div>

	{#if canWrite}
		<HeartbeatSheet
			bind:open={sheetOpen}
			{slug}
			heartbeat={hb}
			onsaved={() => void res.refresh()}
		/>
		<ConfirmDialog
			scope="heartbeats"
			bind:open={delOpen}
			title={t('heartbeats.delete.title', { name: hb.name })}
			description={t('heartbeats.delete.text')}
			confirmLabel={t('heartbeats.delete.confirm')}
			onconfirm={handleDelete}
		/>
	{/if}
{/if}

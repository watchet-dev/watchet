<script lang="ts">
	// Pending storage target changes of every workspace (S14-API-5): Approve behind the admin's
	// password, Cancel at once. Hidden while nothing is pending.
	import { poll } from '#lib/api/poll.svelte.js';
	import type { PendingTarget } from '#lib/api/types/admin.js';
	import { explainProbe } from '#lib/components/backups/probe.js';
	import { pendingPhase } from '#lib/components/backups/targets.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { approveTarget, cancelPendingTarget, listPendingTargets } from './backupTargets.js';

	const res = poll((signal) => listPendingTargets(signal), 30_000);
	$effect(() => res.start());

	let approving = $state<PendingTarget | null>(null);
	let open = $state(false);
	let busyId = $state('');

	$effect(() => {
		if (!open) approving = null;
	});

	function handleAsk(tg: PendingTarget) {
		approving = tg;
		open = true;
	}

	async function handleApprove(token: string | undefined) {
		const tg = approving;
		if (!tg) return;
		try {
			await approveTarget(tg.id, token ?? '');
		} catch (e) {
			throw explainProbe(e);
		}
		await res.refresh();
	}

	async function handleCancel(tg: PendingTarget) {
		busyId = tg.id;
		try {
			await cancelPendingTarget(tg.id);
			toast.success(t('admin.sys.targets_cancelled'));
			await res.refresh();
		} catch (e) {
			toast.error(errorMessage(e, 'backups'));
		} finally {
			busyId = '';
		}
	}

	const place = (tg: PendingTarget) =>
		tg.kind === 'hub'
			? t('backups.target.hub')
			: `${tg.endpoint} / ${tg.bucket}${tg.prefix ? ` / ${tg.prefix}` : ''}`;
</script>

{#if res.error && !res.data}
	<ErrorState error={res.error} scope="backups" onretry={res.refresh} />
{:else if res.data?.length}
	<Card.Root class="col-span-2">
		<Card.Header class="pb-2">
			<Card.Title>{t('admin.sys.targets')}</Card.Title>
		</Card.Header>
		<ul class="px-5 pb-3">
			{#each res.data as tg (tg.id)}
				{@const phase = pendingPhase(tg, Date.now())}
				<li
					class="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-border-subtle py-3 last:border-b-0"
				>
					<div class="min-w-0 flex-1">
						<p class="text-[0.8125rem] font-medium text-text-primary">
							{tg.workspace_name}
							<span class="font-normal text-text-tertiary">({tg.workspace_slug})</span>
						</p>
						<p class="truncate font-mono text-xs text-text-secondary" title={place(tg)}>
							{place(tg)}
						</p>
						<p class="text-xs text-text-tertiary">
							{t('backups.target.proposed', {
								by: tg.proposed_by,
								time: formatDateTime(tg.proposed_ms)
							})}
						</p>
					</div>
					<StatusBadge tone={phase === 'proposed' ? 'warning' : 'info'}>
						{t(`admin.sys.targets_state.${phase}`)}
					</StatusBadge>
					{#if phase === 'proposed'}
						<Button size="sm" onclick={() => handleAsk(tg)}>
							{t('admin.sys.targets_approve')}
						</Button>
					{/if}
					<Button
						variant="outline"
						size="sm"
						loading={busyId === tg.id}
						onclick={() => handleCancel(tg)}
					>
						{t('backups.target.cancel')}
					</Button>
				</li>
			{/each}
		</ul>
	</Card.Root>
{/if}

{#if approving}
	<ConfirmDialog
		bind:open
		tone="primary"
		scope="backups"
		title={t('admin.sys.targets_approve_title', { workspace: approving.workspace_name })}
		description={t('admin.sys.targets_approve_text', { place: place(approving) })}
		confirmLabel={t('admin.sys.targets_approve')}
		confirmAction={{ action: 'backup.target_approve', target: approving.id }}
		onconfirm={handleApprove}
	/>
{/if}

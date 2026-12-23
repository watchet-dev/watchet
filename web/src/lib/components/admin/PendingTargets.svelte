<script lang="ts">
	// Pending storage changes of every workspace (S14-API-5, S14-UI-1) in Admin → Backup storage:
	// Approve behind the admin's password (and a code with two-factor sign-in), Cancel at once. The
	// list is the admin layout's poll, so the menu's count follows every action here.
	import type { PendingTarget } from '#lib/api/types/admin.js';
	import { explainProbe } from '#lib/components/backups/probe.js';
	import { serverAddress } from '#lib/components/backups/serverForm.js';
	import { applyErrorKey, pendingPhase } from '#lib/components/backups/targets.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import { approveTarget, cancelPendingTarget } from './backupTargets.js';
	import { pendingTargets as res } from './pendingTargets.svelte.js';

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

	const address = (tg: PendingTarget) =>
		(tg.kind === 'sftp'
			? [`sftp://${tg.username}@${serverAddress(tg)}`, tg.path]
			: [tg.endpoint, tg.bucket, tg.prefix]
		)
			.filter(Boolean)
			.join(' / ');
	const place = (tg: PendingTarget) => (tg.kind === 'hub' ? t('backups.target.hub') : address(tg));
</script>

{#if res.loading && !res.data}
	<Skeleton rows={2} height={54} />
{:else if res.error && !res.data}
	<ErrorState error={res.error} scope="backups" onretry={res.refresh} />
{:else if !res.data?.length}
	<Card.Root>
		<EmptyState
			icon={ArrowLeftRight}
			title={t('admin.storage.empty_title')}
			text={t('admin.storage.empty_text')}
		/>
	</Card.Root>
{:else}
	<Card.Root>
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('admin.storage.col_status')}</Table.Head>
					<Table.Head>{t('admin.storage.col_workspace')}</Table.Head>
					<Table.Head>{t('admin.storage.col_storage')}</Table.Head>
					<Table.Head>{t('admin.storage.col_proposed')}</Table.Head>
					<Table.Head>{t('admin.storage.col_effective')}</Table.Head>
					<Table.Head><span class="sr-only">{t('settings.actions')}</span></Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each res.data as tg (tg.id)}
					{@const phase = pendingPhase(tg, Date.now())}
					<Table.Row>
						<Table.Cell>
							<StatusBadge tone={phase === 'proposed' ? 'warning' : 'info'}>
								{t(`admin.sys.targets_state.${phase}`)}
							</StatusBadge>
						</Table.Cell>
						<Table.Cell>
							<div class="font-medium text-text-primary">{tg.workspace_name}</div>
							<div class="font-mono text-xs text-text-tertiary">{tg.workspace_slug}</div>
						</Table.Cell>
						<Table.Cell class="max-w-[24rem]">
							{#if tg.kind !== 'hub' && tg.name}
								<div class="truncate font-medium text-text-primary" title={tg.name}>{tg.name}</div>
								<div class="truncate font-mono text-xs text-text-tertiary" title={address(tg)}>
									{address(tg)}
								</div>
							{:else}
								<div class="truncate font-mono text-xs" title={place(tg)}>{place(tg)}</div>
							{/if}
						</Table.Cell>
						<Table.Cell class="text-text-secondary">
							<div>{tg.proposed_by}</div>
							<TimeAgo ms={tg.proposed_ms} style="short" class="text-xs text-text-tertiary" />
						</Table.Cell>
						<Table.Cell class="text-text-secondary">
							{#if tg.effective_ms != null}
								{formatDateTime(tg.effective_ms)}
							{:else}
								<span class="text-text-tertiary">{t('admin.storage.after_approval')}</span>
							{/if}
							{#if tg.apply_error}
								<div class="max-w-[20rem] text-xs whitespace-normal text-warning">
									{t('backups.target.apply_failed', {
										time: tg.apply_error_ms != null ? formatDateTime(tg.apply_error_ms) : '—',
										reason: t(applyErrorKey(tg.apply_error))
									})}
								</div>
							{/if}
						</Table.Cell>
						<Table.Cell>
							<div class="flex justify-end gap-2">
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
							</div>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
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

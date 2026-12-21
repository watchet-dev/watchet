<script lang="ts">
	// Where the workspace's dumps are stored (S14-UI-1): the current target, a pending change with
	// Cancel, and the forms to switch to an own bucket or back to hub storage.
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Target } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { cancelTarget, getTarget } from './data.js';
	import TargetDialog from './TargetDialog.svelte';
	import { pendingPhase, versioningKey } from './targets.js';

	type Props = { slug: string; canWrite: boolean; onChanged: () => void };
	let { slug, canWrite, onChanged }: Props = $props();

	const res = poll((signal) => getTarget(slug, signal), 30_000);
	$effect(() => res.start());

	let asking = $state<'hub' | 'bucket' | null>(null);
	let cancelling = $state(false);

	const current = $derived(res.data?.current ?? null);
	const pending = $derived(res.data?.pending ?? null);

	async function handleCancel() {
		cancelling = true;
		try {
			await cancelTarget(slug);
			toast.success(t('backups.target.cancelled'));
			await res.refresh();
			onChanged();
		} catch (e) {
			toast.error(errorMessage(e, 'backups'));
		} finally {
			cancelling = false;
		}
	}

	function handleDone() {
		void res.refresh();
		onChanged();
	}

	const place = (tg: Target) =>
		`${tg.endpoint} / ${tg.bucket}${tg.prefix ? ` / ${tg.prefix}` : ''}`;
</script>

{#snippet row(name: string, value: string, mono = false)}
	<div class="flex items-baseline gap-4 py-1">
		<dt class="w-28 shrink-0 text-[0.8125rem] text-text-tertiary">{name}</dt>
		<dd
			class="min-w-0 flex-1 truncate text-[0.8125rem] {mono ? 'font-mono text-xs' : ''}"
			title={value}
		>
			{value}
		</dd>
	</div>
{/snippet}

<Card.Root class="mb-6">
	<Card.Header class="pb-2">
		<Card.Title>{t('backups.target.title')}</Card.Title>
	</Card.Header>
	<div class="px-5 pb-5">
		{#if res.error && !res.data}
			<ErrorState scope="backups" error={res.error} onretry={res.refresh} />
		{:else if res.data}
			{#if current}
				<p class="text-sm font-medium text-text-primary">{t('backups.target.own')}</p>
				<dl class="mt-1">
					{@render row(t('backups.target.endpoint'), current.endpoint, true)}
					{@render row(t('backups.target.bucket'), current.bucket, true)}
					{@render row(t('backups.target.prefix'), current.prefix || '—', true)}
					{@render row(t('backups.target.region'), current.region, true)}
					{@render row(
						t('backups.target.versioning'),
						t(`backups.target.versioning_${versioningKey(current.versioning)}`)
					)}
				</dl>
			{:else}
				<p class="text-sm font-medium text-text-primary">{t('backups.target.hub')}</p>
				<p class="mt-1 text-[0.8125rem] text-text-secondary">{t('backups.target.hub_text')}</p>
			{/if}

			{#if pending}
				{@const phase = pendingPhase(pending, Date.now())}
				<Callout tone="info" class="mt-4">
					<p class="font-medium text-text-primary">
						{pending.kind === 'hub'
							? t('backups.target.pending_hub')
							: t('backups.target.pending_bucket', { place: place(pending) })}
					</p>
					<p class="mt-1">
						{t('backups.target.proposed', {
							by: pending.proposed_by,
							time: formatDateTime(pending.proposed_ms)
						})}
					</p>
					{#if phase === 'proposed'}
						<p>{t('backups.target.awaits')}</p>
					{:else}
						<p>
							{t('backups.target.approved', {
								by: pending.approved_by ?? '—',
								time: pending.approved_ms != null ? formatDateTime(pending.approved_ms) : '—'
							})}
						</p>
						<p>
							{phase === 'due'
								? t('backups.target.due')
								: t('backups.target.effective', {
										time: pending.effective_ms != null ? formatDateTime(pending.effective_ms) : '—'
									})}
						</p>
					{/if}
					{#if canWrite}
						<Button
							variant="outline"
							size="sm"
							class="mt-3"
							loading={cancelling}
							onclick={handleCancel}
						>
							{t('backups.target.cancel')}
						</Button>
					{/if}
				</Callout>
			{:else if canWrite}
				<div class="mt-4 flex gap-2">
					<Button variant="outline" size="sm" onclick={() => (asking = 'bucket')}>
						{t('backups.target.use_bucket')}
					</Button>
					{#if current}
						<Button variant="outline" size="sm" onclick={() => (asking = 'hub')}>
							{t('backups.target.use_hub')}
						</Button>
					{/if}
				</div>
			{/if}
		{/if}
	</div>
</Card.Root>

{#if asking}
	<TargetDialog {slug} kind={asking} onClose={() => (asking = null)} onDone={handleDone} />
{/if}

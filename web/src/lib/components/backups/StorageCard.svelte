<script lang="ts">
	// Where the workspace's dumps are stored (S14-UI-1): one line with the current target and a pending
	// change; the details, Cancel and the forms to switch to an own bucket or back to hub storage and to
	// replace the bucket's key are in a side sheet. A workspace with hub storage turned off by a hub
	// admin gets a warning instead.
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Target } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { cancelTarget, getTarget } from './data.js';
	import TargetDialog from './TargetDialog.svelte';
	import TargetKeyDialog from './TargetKeyDialog.svelte';
	import TargetProblems from './TargetProblems.svelte';
	import { deletionIsFinal, hubStorageOff, pendingPhase, versioningKey } from './targets.js';

	type Props = { slug: string; canWrite: boolean; onChanged: () => void };
	let { slug, canWrite, onChanged }: Props = $props();

	const res = poll((signal) => getTarget(slug, signal), 30_000);
	$effect(() => res.start());

	let asking = $state<'hub' | 'bucket' | null>(null);
	let replacingKey = $state(false);
	let details = $state(false);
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

	function handleAsk(kind: 'hub' | 'bucket') {
		details = false;
		asking = kind;
	}

	function handleReplaceKey() {
		details = false;
		replacingKey = true;
	}

	const what = (tg: Target) =>
		tg.kind === 'hub'
			? t('backups.target.what_hub')
			: t('backups.target.what_bucket', { name: tg.name });

	/** The one-line state of a pending change; its full text is in the sheet. */
	function pendingLine(tg: Target): string {
		const phase = pendingPhase(tg, Date.now());
		if (phase === 'proposed') return t('backups.target.line_waits', { what: what(tg) });
		if (phase === 'due') return t('backups.target.line_due', { what: what(tg) });
		return t('backups.target.line_effective', {
			what: what(tg),
			time: tg.effective_ms != null ? formatDateTime(tg.effective_ms) : '—'
		});
	}

	const line = (cur: Target | null) =>
		cur ? t('backups.target.line_own', { name: cur.name }) : t('backups.target.line_hub');
</script>

{#snippet row(name: string, value: string, mono = false)}
	<div class="flex items-baseline gap-4 py-1">
		<dt class="w-28 shrink-0 text-[0.8125rem] text-text-tertiary">{name}</dt>
		<dd class="min-w-0 flex-1 text-[0.8125rem] break-all {mono ? 'font-mono text-xs' : ''}">
			{value}
		</dd>
	</div>
{/snippet}

{#if res.error && !res.data}
	<div class="mb-6"><ErrorState scope="backups" error={res.error} onretry={res.refresh} /></div>
{:else if res.data}
	<div class="mb-6 rounded-xl border border-border-subtle bg-surface px-4 py-2.5">
		<div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
			<p class="min-w-0 truncate text-sm font-medium text-text-primary" title={line(current)}>
				{line(current)}
			</p>
			<Button variant="ghost" size="sm" onclick={() => (details = true)}>
				{t('backups.target.details')}
			</Button>
		</div>
		{#if pending}
			<p class="text-[0.8125rem] text-text-secondary">{pendingLine(pending)}</p>
		{/if}
	</div>
	<TargetProblems status={res.data} />
	{#if hubStorageOff(res.data)}
		<Callout tone="warning" class="-mt-2 mb-6">
			{#snippet action()}
				{#if canWrite && !pending}
					<Button variant="outline" size="sm" onclick={() => handleAsk('bucket')}>
						{t('backups.target.use_bucket')}
					</Button>
				{/if}
			{/snippet}
			{t('backups.target.hub_off')}
		</Callout>
	{/if}

	<Sheet bind:open={details} title={t('backups.target.title')}>
		{#if current}
			<p class="text-sm font-medium text-text-primary">{t('backups.target.own')}</p>
			<dl class="mt-1">
				{@render row(t('backups.target.name'), current.name)}
				<!-- The hub blanks the address and the key for members without backups.manage. -->
				{#if current.endpoint}
					{@render row(t('backups.target.endpoint'), current.endpoint, true)}
					{@render row(t('backups.target.bucket'), current.bucket, true)}
					{@render row(t('backups.target.prefix'), current.prefix || '—', true)}
					{@render row(t('backups.target.region'), current.region, true)}
					{@render row(t('backups.target.path_style'), current.path_style ? '✓' : '—')}
					{@render row(t('backups.target.access_key'), current.access_key_id, true)}
				{/if}
				{@render row(
					t('backups.target.versioning'),
					t(`backups.target.versioning_${versioningKey(current.versioning)}`)
				)}
			</dl>
			{#if deletionIsFinal(current)}
				<Callout tone="warning" class="mt-2">{t('backups.target.no_versioning')}</Callout>
			{/if}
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
						: t('backups.target.pending_bucket', { place: pending.name })}
				</p>
				{#if deletionIsFinal(pending)}
					<p class="mt-1">{t('backups.target.no_versioning')}</p>
				{/if}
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
			</Callout>
		{/if}
		{#if canWrite}
			<div class="mt-4 flex flex-wrap gap-2">
				{#if pending}
					<Button variant="outline" size="sm" loading={cancelling} onclick={handleCancel}>
						{t('backups.target.cancel')}
					</Button>
				{:else}
					<Button variant="outline" size="sm" onclick={() => handleAsk('bucket')}>
						{t('backups.target.use_bucket')}
					</Button>
					{#if current && res.data.hub_storage}
						<Button variant="outline" size="sm" onclick={() => handleAsk('hub')}>
							{t('backups.target.use_hub')}
						</Button>
					{/if}
				{/if}
				{#if current}
					<Button variant="outline" size="sm" onclick={handleReplaceKey}>
						{t('backups.target.replace_key')}
					</Button>
				{/if}
			</div>
		{/if}
	</Sheet>
{/if}

{#if asking}
	<TargetDialog {slug} kind={asking} onClose={() => (asking = null)} onDone={handleDone} />
{/if}

{#if replacingKey && current}
	<TargetKeyDialog
		{slug}
		target={current}
		onClose={() => (replacingKey = false)}
		onDone={handleDone}
	/>
{/if}

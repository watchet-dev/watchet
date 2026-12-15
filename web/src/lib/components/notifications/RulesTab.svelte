<script lang="ts">
	// Rules tab (Stage 1 A.11): kind, scope, threshold/duration, repeat, channels, enabled toggle.
	import Plus from '@lucide/svelte/icons/plus';
	import { all, api } from '#lib/api/http.js';
	import { poll, type Resource } from '#lib/api/poll.svelte.js';
	import type { Channel, Rule } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import { sourceLabel } from './kinds.js';
	import { sortRules } from './rule.js';
	import RuleDialog from './RuleDialog.svelte';
	import RuleRow from './RuleRow.svelte';
	import { alertsPath } from './scope.js';
	import { canTarget, Targets } from './targets.svelte.js';
	import * as Table from '#lib/components/ui/table/index.js';

	/** `slug` null: the hub's own rules, which have no per-object overrides. */
	type Props = { slug: string | null; channels: Resource<Channel[]>; canWrite: boolean };
	let { slug, channels, canWrite }: Props = $props();

	const rules = $derived.by(() => {
		const s = slug;
		return poll(() => all<Rule>(alertsPath(s, '/alert-rules')), 30_000);
	});
	$effect(() => rules.start());
	const targets = $derived(new Targets(slug));

	const sorted = $derived(sortRules(rules.data ?? []));
	const globals = $derived(sorted.filter((r) => r.global));
	const canOverride = $derived(globals.some((g) => canTarget(g.target_type)));
	const names = $derived(new Map((channels.data ?? []).map((c) => [c.id, c.name])));

	$effect(() => {
		for (const type of new Set(sorted.filter((r) => !r.global).map((r) => r.target_type)))
			void targets.load(type).catch(() => {});
	});

	let editing = $state<Rule | null>(null);
	let dialogOpen = $state(false);
	let deleting = $state<Rule | null>(null);
	let deleteOpen = $state(false);
	let toggleError = $state<string | null>(null);

	function openDialog(r: Rule | null) {
		editing = r;
		dialogOpen = true;
	}

	async function handleToggle(r: Rule, enabled: boolean) {
		toggleError = null;
		try {
			await api.patch(alertsPath(slug, `/alert-rules/${r.id}`), { enabled });
		} catch (e) {
			toggleError = errorMessage(e);
		}
		void rules.refresh();
	}
</script>

<div class="mb-4 flex items-center justify-between gap-4">
	<p class="text-[0.8125rem] text-text-secondary">
		{slug === null ? t('notifications.rule.intro_hub') : t('notifications.rule.intro')}
	</p>
	{#if canWrite && canOverride}
		<Button variant="default" onclick={() => openDialog(null)}>
			<Plus class="size-4" />{t('notifications.rule.add')}
		</Button>
	{/if}
</div>
{#if toggleError}<p role="alert" class="mb-3 text-[0.8125rem] text-danger">{toggleError}</p>{/if}

{#if rules.error && !rules.data}
	<ErrorState error={rules.error} onretry={rules.refresh} />
{:else if !rules.data}
	<Skeleton class="h-64 rounded-xl" />
{:else}
	<div class="overflow-hidden rounded-xl border border-border-subtle bg-surface">
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('notifications.col.kind')}</Table.Head>
					<Table.Head>{t('notifications.col.scope')}</Table.Head>
					<Table.Head>{t('notifications.col.condition')}</Table.Head>
					<Table.Head>{t('notifications.col.repeat')}</Table.Head>
					<Table.Head>{t('notifications.col.channels')}</Table.Head>
					<Table.Head>{t('notifications.col.enabled')}</Table.Head>
					{#if canWrite}<Table.Head>
							<span class="sr-only">{t('notifications.col.actions')}</span>
						</Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each sorted as r, i (r.id)}
					{#if i === 0 || sorted[i - 1].target_type !== r.target_type}
						<Table.Row class="border-t border-border-subtle bg-canvas/40">
							<Table.Cell
								colspan={7}
								class="px-4 pt-3 pb-1.5 text-[0.6875rem] leading-4 font-semibold tracking-[0.06em] text-text-muted uppercase"
							>
								{sourceLabel(r.target_type)}
							</Table.Cell>
						</Table.Row>
					{/if}
					<RuleRow
						rule={r}
						target={targets.label(r.target_type, r.target_id)}
						channels={names}
						{canWrite}
						onedit={() => openDialog(r)}
						ondelete={() => {
							deleting = r;
							deleteOpen = true;
						}}
						ontoggle={(v: boolean) => handleToggle(r, v)}
					/>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}

{#if canWrite}
	<RuleDialog
		bind:open={dialogOpen}
		{slug}
		rule={editing}
		{globals}
		channels={channels.data ?? []}
		{targets}
		onsaved={() => rules.refresh()}
	/>
	<ConfirmDialog
		bind:open={deleteOpen}
		title={t('notifications.rule.delete_title', { name: deleting?.name ?? '' })}
		confirmLabel={t('common.delete')}
		description={t('notifications.rule.delete_text')}
		onconfirm={async () => {
			await api.del(alertsPath(slug, `/alert-rules/${deleting?.id ?? ''}`));
			await rules.refresh();
		}}
	/>
{/if}

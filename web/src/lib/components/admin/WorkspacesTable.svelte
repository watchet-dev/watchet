<script lang="ts">
	// Admin workspace list: status, counts, role, whether checks may reach private targets, and the
	// row actions for each status.
	import Pager from '#lib/components/common/Pager.svelte';
	import { ws } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { daysLeft, formatDateTime } from '#lib/utils/time.js';
	import { canRestore, statusTone, type Transition } from './status.js';
	import WorkspaceActions from './WorkspaceActions.svelte';

	type Props = {
		items: Workspace[];
		/** allow_private_targets by workspace id; a missing id is not read yet. */
		privateTargets: Record<string, boolean>;
		/** allow_hub_storage by workspace id; a missing id is not read yet. */
		hubStorage: Record<string, boolean>;
		onrename: (w: Workspace) => void;
		onlimits: (w: Workspace) => void;
		ontransition: (w: Workspace, tr: Transition) => void;
		onowner: (w: Workspace) => void;
		onownership: (w: Workspace) => void;
	};
	let { items, privateTargets, hubStorage, ...actions }: Props = $props();

	const SHOWN = new Set(['members', 'invites_open']);
	const extra = (w: Workspace) =>
		Object.entries(w.counts ?? {})
			.filter(([k]) => !SHOWN.has(k))
			.map(([k, n]) => `${k} ${n}`)
			.join(' · ');
</script>

<Card.Root>
	<Pager {items}>
		{#snippet children(pageItems: typeof items)}
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head>{t('admin.ws.col_workspace')}</Table.Head>
						<Table.Head>{t('admin.ws.col_status')}</Table.Head>
						<Table.Head>{t('admin.ws.col_owner')}</Table.Head>
						<Table.Head>{t('admin.ws.col_role')}</Table.Head>
						<Table.Head class="text-right">{t('admin.ws.col_members')}</Table.Head>
						<Table.Head class="text-right">{t('admin.ws.col_invites')}</Table.Head>
						<Table.Head>{t('admin.ws.col_objects')}</Table.Head>
						<Table.Head>{t('admin.ws.col_private')}</Table.Head>
						<Table.Head>{t('admin.ws.col_hub_storage')}</Table.Head>
						<Table.Head>{t('admin.ws.col_created')}</Table.Head>
						<Table.Head><span class="sr-only">{t('settings.actions')}</span></Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as w (w.id)}
						{@const allowed = w.status === 'deleted' ? undefined : privateTargets[w.id]}
						{@const hubAllowed = w.status === 'deleted' ? undefined : hubStorage[w.id]}
						<Table.Row>
							<Table.Cell>
								{#if w.status === 'deleted'}
									<div class="font-medium text-text-primary">{w.name}</div>
								{:else}
									<!-- A non-member admin lands on the "No access" card, which offers to add themselves. -->
									<a href={ws(w.slug)} class="font-medium text-text-primary hover:underline">
										{w.name}
									</a>
								{/if}
								<div class="font-mono text-xs text-text-tertiary">{w.slug}</div>
							</Table.Cell>
							<Table.Cell>
								<div class="flex items-center gap-2">
									<StatusBadge tone={statusTone[w.status]}>
										{t(`admin.ws.status.${w.status}`)}
									</StatusBadge>
									{#if w.status === 'deleted' && w.purge_at != null}
										<span class="text-xs text-text-tertiary" title={formatDateTime(w.purge_at)}>
											{canRestore(w)
												? tn('admin.ws.purge_in', daysLeft(w.purge_at))
												: t('admin.ws.purge_due')}
										</span>
									{/if}
								</div>
							</Table.Cell>
							<Table.Cell class="text-text-secondary">
								{#if w.owner}
									<div>{w.owner.name}</div>
									<div class="text-xs text-text-tertiary">{w.owner.email}</div>
								{:else}—{/if}
							</Table.Cell>
							<Table.Cell class="text-text-secondary">
								{w.role ? t(`settings.role.${w.role}`) : '—'}
							</Table.Cell>
							<Table.Cell class="text-right">{w.counts?.members ?? '—'}</Table.Cell>
							<Table.Cell class="text-right">{w.counts?.invites_open ?? '—'}</Table.Cell>
							<Table.Cell class="text-xs text-text-tertiary">{extra(w) || '—'}</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								{#if allowed}
									<StatusBadge tone="warning">{t('admin.ws.private_on')}</StatusBadge>
								{:else if allowed === false}{t('admin.ws.private_off')}{:else}—{/if}
							</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								{#if hubAllowed}
									{t('admin.ws.hub_storage_on')}
								{:else if hubAllowed === false}{t('admin.ws.hub_storage_off')}{:else}—{/if}
							</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								<TimeAgo ms={w.created} style="short" />
							</Table.Cell>
							<Table.Cell class="text-right">
								<WorkspaceActions {w} {...actions} />
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

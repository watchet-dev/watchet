<script lang="ts">
	// Admin workspace list: status, counts, role, and the row actions for each status.
	import Pager from '#lib/components/common/Pager.svelte';
	import { ws } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { daysLeft, formatDateTime } from '#lib/utils/time.js';
	import { canRestore, statusTone, transitions, type Transition } from './status.js';

	type Props = {
		items: Workspace[];
		onrename: (w: Workspace) => void;
		onprivate: (w: Workspace) => void;
		ontransition: (w: Workspace, tr: Transition) => void;
		onowner: (w: Workspace) => void;
		onownership: (w: Workspace) => void;
	};
	let { items, onrename, onprivate, ontransition, onowner, onownership }: Props = $props();

	/** The emergency ownership invite exists only while the owner, if any, is the only member (D-12). */
	const ownerAlone = (w: Workspace) =>
		w.status === 'active' && (w.counts?.members ?? 0) <= (w.owner ? 1 : 0);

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
						<Table.Head>{t('admin.ws.col_created')}</Table.Head>
						<Table.Head><span class="sr-only">{t('settings.actions')}</span></Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as w (w.id)}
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
								<TimeAgo ms={w.created} style="short" />
							</Table.Cell>
							<Table.Cell class="text-right">
								<div class="flex justify-end gap-1">
									{#if w.status !== 'deleted'}
										<Button size="sm" variant="ghost" onclick={() => onrename(w)}>
											{t('admin.ws.rename')}
										</Button>
										<Button size="sm" variant="ghost" onclick={() => onprivate(w)}>
											{t('admin.ws.private')}
										</Button>
										<Button size="sm" variant="ghost" onclick={() => onowner(w)}>
											{t('admin.ws.owner')}
										</Button>
										{#if ownerAlone(w)}
											<Button size="sm" variant="ghost" onclick={() => onownership(w)}>
												{t('admin.ws.ownership_invite')}
											</Button>
										{/if}
									{/if}
									{#each transitions(w.status) as tr (tr)}
										<Button
											size="sm"
											variant={tr === 'delete' ? 'destructive' : 'ghost'}
											disabled={tr === 'restore' && !canRestore(w)}
											onclick={() => ontransition(w, tr)}
										>
											{t(`admin.ws.${tr}`)}
										</Button>
									{/each}
								</div>
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

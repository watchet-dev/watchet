<script lang="ts">
	// Admin workspace list: status, counts, role, and the row actions for each status.
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/settings/Badge.svelte';
	import Button from '#lib/components/settings/Button.svelte';
	import { dateTime, daysLeft, relTime } from '#lib/components/settings/format.js';
	import { card, td, th } from '#lib/components/settings/table.js';
	import { canRestore, statusTone, transitions, type Transition } from './status.js';

	type Props = {
		items: Workspace[];
		onrename: (w: Workspace) => void;
		ontransition: (w: Workspace, tr: Transition) => void;
	};
	let { items, onrename, ontransition }: Props = $props();

	const SHOWN = new Set(['members', 'invites_open']);
	const extra = (w: Workspace) =>
		Object.entries(w.counts ?? {})
			.filter(([k]) => !SHOWN.has(k))
			.map(([k, n]) => `${k} ${n}`)
			.join(' · ');
</script>

<div class={card}>
	<table class="w-full border-collapse">
		<thead>
			<tr>
				<th class={th}>{t('admin.ws.col_workspace')}</th>
				<th class={th}>{t('admin.ws.col_status')}</th>
				<th class={th}>{t('admin.ws.col_role')}</th>
				<th class="{th} text-right">{t('admin.ws.col_members')}</th>
				<th class="{th} text-right">{t('admin.ws.col_invites')}</th>
				<th class={th}>{t('admin.ws.col_objects')}</th>
				<th class={th}>{t('admin.ws.col_created')}</th>
				<th class={th}><span class="sr-only">{t('settings.actions')}</span></th>
			</tr>
		</thead>
		<tbody>
			{#each items as w (w.id)}
				<tr class="hover:bg-fill-hover">
					<td class={td}>
						<div class="font-medium text-text-primary">{w.name}</div>
						<div class="font-mono text-xs text-text-tertiary">{w.slug}</div>
					</td>
					<td class={td}>
						<div class="flex items-center gap-2">
							<Badge tone={statusTone[w.status]} dot>{t(`admin.ws.status.${w.status}`)}</Badge>
							{#if w.status === 'deleted' && w.purge_at != null}
								<span class="text-xs text-text-tertiary" title={dateTime(w.purge_at)}>
									{canRestore(w)
										? tn('admin.ws.purge_in', daysLeft(w.purge_at))
										: t('admin.ws.purge_due')}
								</span>
							{/if}
						</div>
					</td>
					<td class="{td} text-text-secondary">
						{w.role ? t(`settings.role.${w.role}`) : '—'}
					</td>
					<td class="{td} text-right">{w.counts?.members ?? '—'}</td>
					<td class="{td} text-right">{w.counts?.invites_open ?? '—'}</td>
					<td class="{td} text-xs text-text-tertiary">{extra(w) || '—'}</td>
					<td class="{td} text-text-tertiary" title={dateTime(w.created)}>{relTime(w.created)}</td>
					<td class="{td} text-right">
						<div class="flex justify-end gap-1">
							{#if w.status !== 'deleted'}
								<Button size="sm" variant="ghost" onclick={() => onrename(w)}>
									{t('admin.ws.rename')}
								</Button>
							{/if}
							{#each transitions(w.status) as tr (tr)}
								<Button
									size="sm"
									variant={tr === 'delete' ? 'danger' : 'ghost'}
									disabled={tr === 'restore' && !canRestore(w)}
									onclick={() => ontransition(w, tr)}
								>
									{t(`admin.ws.${tr}`)}
								</Button>
							{/each}
						</div>
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

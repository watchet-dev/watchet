<script lang="ts">
	// Admin user list: status, admin flag, memberships, last seen; row actions except on oneself.
	import type { AdminUser } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/settings/Badge.svelte';
	import Button from '#lib/components/settings/Button.svelte';
	import { dateTime, relTime } from '#lib/components/settings/format.js';
	import { card, td, th } from '#lib/components/settings/table.js';
	import type { UserChange } from './status.js';

	type Props = {
		items: AdminUser[];
		selfId: string;
		onchange: (u: AdminUser, change: UserChange) => void;
	};
	let { items, selfId, onchange }: Props = $props();
</script>

<div class={card}>
	<table class="w-full border-collapse">
		<thead>
			<tr>
				<th class={th}>{t('admin.users.col_user')}</th>
				<th class={th}>{t('admin.users.col_status')}</th>
				<th class="{th} text-right">{t('admin.users.col_workspaces')}</th>
				<th class={th}>{t('admin.users.col_seen')}</th>
				<th class={th}>{t('admin.users.col_created')}</th>
				<th class={th}><span class="sr-only">{t('settings.actions')}</span></th>
			</tr>
		</thead>
		<tbody>
			{#each items as u (u.id)}
				<tr class="hover:bg-fill-hover">
					<td class={td}>
						<div class="flex items-center gap-2">
							<span class="font-medium text-text-primary">{u.name}</span>
							{#if u.id === selfId}<Badge>{t('settings.you')}</Badge>{/if}
						</div>
						<div class="text-xs text-text-tertiary">{u.email}</div>
					</td>
					<td class={td}>
						<div class="flex gap-1.5">
							{#if u.disabled}
								<Badge tone="danger" dot>{t('admin.users.disabled')}</Badge>
							{:else}
								<Badge tone="success" dot>{t('admin.users.active')}</Badge>
							{/if}
							{#if u.is_admin}<Badge tone="info">{t('admin.users.admin')}</Badge>{/if}
						</div>
					</td>
					<td class="{td} text-right">{u.memberships}</td>
					<td class="{td} text-text-tertiary">
						{#if u.last_seen_ms}
							<span title={dateTime(u.last_seen_ms)}>{relTime(u.last_seen_ms)}</span>
						{:else}
							{t('admin.users.never')}
						{/if}
					</td>
					<td class="{td} text-text-tertiary" title={dateTime(u.created)}>{relTime(u.created)}</td>
					<td class="{td} text-right">
						{#if u.id !== selfId}
							<div class="flex justify-end gap-1">
								<Button
									size="sm"
									variant="ghost"
									onclick={() => onchange(u, u.is_admin ? 'revoke' : 'grant')}
								>
									{u.is_admin ? t('admin.users.revoke') : t('admin.users.grant')}
								</Button>
								{#if u.disabled}
									<Button size="sm" variant="ghost" onclick={() => onchange(u, 'enable')}>
										{t('admin.users.enable')}
									</Button>
								{:else}
									<Button size="sm" variant="danger" onclick={() => onchange(u, 'disable')}>
										{t('admin.users.disable')}
									</Button>
								{/if}
							</div>
						{/if}
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

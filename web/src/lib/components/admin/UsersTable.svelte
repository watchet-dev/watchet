<script lang="ts">
	// Admin user list: status, admin flag, two-factor sign-in, memberships, last seen; row actions
	// except on oneself. Two-factor sign-in of a regular user can be reset here (S18-RST-1); an
	// admin's only with the hub CLI.
	import Pager from '#lib/components/common/Pager.svelte';
	import type { AdminUser } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import type { UserChange } from './status.js';

	type Props = {
		items: AdminUser[];
		selfId: string;
		onchange: (u: AdminUser, change: UserChange) => void;
	};
	let { items, selfId, onchange }: Props = $props();
</script>

<Card.Root>
	<Pager {items}>
		{#snippet children(pageItems)}
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head>{t('admin.users.col_user')}</Table.Head>
						<Table.Head>{t('admin.users.col_status')}</Table.Head>
						<Table.Head>{t('admin.users.col_totp')}</Table.Head>
						<Table.Head class="text-right">{t('admin.users.col_workspaces')}</Table.Head>
						<Table.Head>{t('admin.users.col_seen')}</Table.Head>
						<Table.Head>{t('admin.users.col_created')}</Table.Head>
						<Table.Head><span class="sr-only">{t('settings.actions')}</span></Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as u (u.id)}
						<Table.Row>
							<Table.Cell>
								<div class="flex items-center gap-2">
									<span class="font-medium text-text-primary">{u.name}</span>
									{#if u.id === selfId}<Badge>{t('settings.you')}</Badge>{/if}
								</div>
								<div class="text-xs text-text-tertiary">{u.email}</div>
							</Table.Cell>
							<Table.Cell>
								<div class="flex gap-1.5">
									{#if u.disabled}
										<StatusBadge tone="danger">{t('admin.users.disabled')}</StatusBadge>
									{:else}
										<StatusBadge tone="success">{t('admin.users.active')}</StatusBadge>
									{/if}
									{#if u.is_admin}<Badge variant="info">{t('admin.users.admin')}</Badge>{/if}
								</div>
							</Table.Cell>
							<Table.Cell>
								{#if u.totp}
									<StatusBadge tone="success">{t('admin.users.totp_on')}</StatusBadge>
								{:else}
									<span class="text-text-tertiary">{t('admin.users.totp_off')}</span>
								{/if}
							</Table.Cell>
							<Table.Cell class="text-right">{u.memberships}</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								{#if u.last_seen_ms}
									<TimeAgo ms={u.last_seen_ms} style="short" />
								{:else}
									{t('admin.users.never')}
								{/if}
							</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								<TimeAgo ms={u.created} style="short" />
							</Table.Cell>
							<Table.Cell class="text-right">
								{#if u.id !== selfId}
									<div class="flex justify-end gap-1">
										{#if u.totp && !u.is_admin}
											<Button size="sm" variant="ghost" onclick={() => onchange(u, 'totp_reset')}>
												{t('admin.users.totp_reset')}
											</Button>
										{/if}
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
											<Button
												size="sm"
												variant="destructive"
												onclick={() => onchange(u, 'disable')}
											>
												{t('admin.users.disable')}
											</Button>
										{/if}
									</div>
								{/if}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

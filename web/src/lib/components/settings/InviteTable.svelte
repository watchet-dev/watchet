<script lang="ts">
	// Open invites table, shared by the workspace Invites tab and the admin Workspaces page. A
	// developer invite shows how many permission keys it grants, as the members list does.
	import { PERMISSIONS } from '#lib/api/types/core.js';
	import type { Invite } from '#lib/api/types/settings.js';
	import { grantedKeys } from './permissions.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { formatDateTime } from '#lib/utils/time.js';

	type Props = {
		invites: Invite[];
		showRole?: boolean;
		showWorkspace?: boolean;
		onrevoke: (inv: Invite) => void;
	};
	let { invites, showRole = false, showWorkspace = false, onrevoke }: Props = $props();
</script>

<Card.Root>
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>{t('settings.invites.email')}</Table.Head>
				{#if showRole}<Table.Head>{t('settings.invites.role')}</Table.Head>{/if}
				{#if showWorkspace}<Table.Head>{t('settings.invites.col_workspace')}</Table.Head>{/if}
				<Table.Head>{t('settings.invites.col_by')}</Table.Head>
				<Table.Head>{t('settings.invites.col_created')}</Table.Head>
				<Table.Head>{t('settings.invites.col_expires')}</Table.Head>
				<Table.Head class="w-28">
					<span class="sr-only">{t('settings.actions')}</span>
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each invites as inv (inv.id)}
				<Table.Row>
					<Table.Cell class="font-medium">{inv.email}</Table.Cell>
					{#if showRole}
						{@const keys = inv.kind === 'workspace' ? grantedKeys(inv.role, inv.permissions) : null}
						<Table.Cell class="text-text-secondary">
							{t(
								inv.kind === 'new_workspace'
									? 'settings.invites.kind_new'
									: `settings.role.${inv.role}`
							)}
							{#if keys !== null}
								<div class="text-xs text-text-tertiary">
									{t('settings.members.keys', { n: keys, total: PERMISSIONS.length })}
								</div>
							{/if}
						</Table.Cell>
					{/if}
					{#if showWorkspace}
						<Table.Cell class="text-text-secondary">{inv.workspace?.name ?? '—'}</Table.Cell>
					{/if}
					<Table.Cell class="text-text-secondary">{inv.created_by.name}</Table.Cell>
					<Table.Cell class="text-text-tertiary">
						<TimeAgo ms={inv.created_ms} style="short" />
					</Table.Cell>
					<Table.Cell class="text-text-tertiary">{formatDateTime(inv.expires_ms)}</Table.Cell>
					<Table.Cell class="text-right">
						<Button size="sm" variant="ghost" onclick={() => onrevoke(inv)}>
							{t('settings.invites.revoke')}
						</Button>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</Card.Root>

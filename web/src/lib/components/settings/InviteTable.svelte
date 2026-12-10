<script lang="ts">
	// Open invites table, shared by the workspace Invites tab and the admin Workspaces page.
	import Pager from '#lib/components/common/Pager.svelte';
	import type { Invite } from '#lib/api/types/settings.js';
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
	<Pager items={invites}>
		{#snippet children(pageItems: typeof invites)}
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
					{#each pageItems as inv (inv.id)}
						<Table.Row>
							<Table.Cell class="font-medium">{inv.email}</Table.Cell>
							{#if showRole}
								<Table.Cell class="text-text-secondary">
									{t(
										inv.kind === 'new_workspace'
											? 'settings.invites.kind_new'
											: `settings.role.${inv.role}`
									)}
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
		{/snippet}
	</Pager>
</Card.Root>

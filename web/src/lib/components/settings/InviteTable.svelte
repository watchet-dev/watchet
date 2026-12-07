<script lang="ts">
	// Open invites table, shared by the workspace Invites tab and the admin Users page.
	import type { Invite } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from './Button.svelte';
	import { dateTime, relTime } from './format.js';
	import { card, td, th } from './table.js';

	type Props = { invites: Invite[]; showRole?: boolean; onrevoke: (inv: Invite) => void };
	let { invites, showRole = false, onrevoke }: Props = $props();
</script>

<div class={card}>
	<table class="w-full border-collapse">
		<thead>
			<tr>
				<th class={th}>{t('settings.invites.email')}</th>
				{#if showRole}<th class={th}>{t('settings.invites.role')}</th>{/if}
				<th class={th}>{t('settings.invites.col_by')}</th>
				<th class={th}>{t('settings.invites.col_created')}</th>
				<th class={th}>{t('settings.invites.col_expires')}</th>
				<th class="{th} w-28"><span class="sr-only">{t('settings.actions')}</span></th>
			</tr>
		</thead>
		<tbody>
			{#each invites as inv (inv.id)}
				<tr class="hover:bg-fill-hover">
					<td class="{td} font-medium">{inv.email}</td>
					{#if showRole}<td class="{td} text-text-secondary">
							{t(`settings.role.${inv.role}`)}
						</td>{/if}
					<td class="{td} text-text-secondary">{inv.created_by.name}</td>
					<td class="{td} text-text-tertiary" title={dateTime(inv.created_ms)}>
						{relTime(inv.created_ms)}
					</td>
					<td class="{td} text-text-tertiary">{dateTime(inv.expires_ms)}</td>
					<td class="{td} text-right">
						<Button size="sm" variant="ghost" onclick={() => onrevoke(inv)}>
							{t('settings.invites.revoke')}
						</Button>
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

<script lang="ts">
	// Audit entries: time, actor, action, the workspace (hub-wide log only), target, IP (empty for
	// observers), details.
	import type { AuditEntry } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { actionLabel, metaLine, telegramName } from './audit.js';

	type Props = { entries: AuditEntry[]; showWorkspace?: boolean };
	let { entries, showWorkspace = false }: Props = $props();

	function actor(e: AuditEntry): string {
		if (e.actor.kind === 'cli') return t('settings.audit.actor_cli');
		if (e.actor.kind === 'system') return t('settings.audit.actor_system');
		if (e.actor.kind === 'telegram') {
			const who = telegramName(e.meta);
			return who
				? t('settings.audit.actor_telegram', { who })
				: t('settings.audit.actor_telegram_plain');
		}
		return e.actor.name ?? e.actor.email ?? e.actor.id ?? '—';
	}
</script>

<Card.Root>
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head class="w-32">{t('settings.audit.col_time')}</Table.Head>
				<Table.Head>{t('settings.audit.col_actor')}</Table.Head>
				<Table.Head>{t('settings.audit.col_action')}</Table.Head>
				{#if showWorkspace}<Table.Head>{t('settings.audit.col_workspace')}</Table.Head>{/if}
				<Table.Head>{t('settings.audit.col_target')}</Table.Head>
				<Table.Head>{t('settings.audit.col_ip')}</Table.Head>
				<Table.Head>{t('settings.audit.col_details')}</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each entries as e (e.id)}
				{@const details = metaLine(e.meta)}
				<Table.Row>
					<Table.Cell class="text-text-tertiary"><TimeAgo ms={e.ts_ms} style="short" /></Table.Cell>
					<Table.Cell>
						<div class="text-text-primary">{actor(e)}</div>
						{#if e.actor.kind === 'user' && e.actor.email}
							<div class="text-xs text-text-tertiary">{e.actor.email}</div>
						{/if}
						{#if e.token}
							<div class="text-xs text-text-tertiary">
								{t('settings.audit.token', { name: e.token })}
							</div>
						{/if}
					</Table.Cell>
					<Table.Cell>
						<span class="text-text-primary" title={e.action}>{actionLabel(e.action)}</span>
					</Table.Cell>
					{#if showWorkspace}
						<Table.Cell class="font-mono text-xs text-text-secondary">
							{e.workspace?.slug ?? '—'}
						</Table.Cell>
					{/if}
					<Table.Cell class="font-mono text-xs text-text-tertiary">
						{e.target.type}:{e.target.id}
					</Table.Cell>
					<Table.Cell class="font-mono text-xs text-text-tertiary">{e.ip || '—'}</Table.Cell>
					<Table.Cell class="max-w-[22.5rem] truncate text-xs text-text-tertiary" title={details}>
						{details || '—'}
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</Card.Root>

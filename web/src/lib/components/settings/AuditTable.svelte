<script lang="ts">
	// Audit entries: time, actor, action, target, IP (empty for observers), details.
	import type { AuditEntry } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { metaLine } from './audit.js';
	import { dateTime, relTime } from './format.js';
	import { card, td, th } from './table.js';

	type Props = { entries: AuditEntry[] };
	let { entries }: Props = $props();

	function actor(e: AuditEntry): string {
		if (e.actor.kind === 'cli') return t('settings.audit.actor_cli');
		if (e.actor.kind === 'system') return t('settings.audit.actor_system');
		return e.actor.name ?? e.actor.email ?? e.actor.id ?? '—';
	}
</script>

<div class="{card} overflow-x-auto">
	<table class="w-full border-collapse">
		<thead>
			<tr>
				<th class="{th} w-32">{t('settings.audit.col_time')}</th>
				<th class={th}>{t('settings.audit.col_actor')}</th>
				<th class={th}>{t('settings.audit.col_action')}</th>
				<th class={th}>{t('settings.audit.col_target')}</th>
				<th class={th}>{t('settings.audit.col_ip')}</th>
				<th class={th}>{t('settings.audit.col_details')}</th>
			</tr>
		</thead>
		<tbody>
			{#each entries as e (e.id)}
				<tr class="hover:bg-fill-hover">
					<td class="{td} text-text-tertiary" title={dateTime(e.ts_ms)}>{relTime(e.ts_ms)}</td>
					<td class={td}>
						<div class="text-text-primary">{actor(e)}</div>
						{#if e.actor.kind === 'user' && e.actor.email}
							<div class="text-xs text-text-tertiary">{e.actor.email}</div>
						{/if}
					</td>
					<td class={td}><code class="font-mono text-xs text-text-primary">{e.action}</code></td>
					<td class="{td} font-mono text-xs text-text-tertiary">{e.target.type}:{e.target.id}</td>
					<td class="{td} font-mono text-xs text-text-tertiary">{e.ip || '—'}</td>
					<td
						class="{td} max-w-[360px] truncate font-mono text-xs text-text-tertiary"
						title={metaLine(e.meta)}
					>
						{metaLine(e.meta) || '—'}
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

<script lang="ts">
	import type { Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { bytes, fullTime } from './format.js';
	import { badge, btn } from './ui.js';

	type Props = {
		snapshots: Snapshot[];
		canRestore: boolean;
		showSource?: boolean;
		onRestore: (s: Snapshot) => void;
	};
	let { snapshots, canRestore, showSource = false, onRestore }: Props = $props();
</script>

{#if !snapshots.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('backups.snap.empty')}</p>
{:else}
	<table class="w-full text-sm">
		<thead>
			<tr class="text-left text-[13px] text-text-tertiary">
				<th class="py-2.5 pl-5 font-normal">{t('backups.snap.time')}</th>
				{#if showSource}<th class="font-normal">{t('backups.col.database')}</th>{/if}
				<th class="text-right font-normal">{t('backups.col.size')}</th>
				<th class="pl-6 font-normal">{t('backups.snap.id')}</th>
				<th class="pr-5"></th>
			</tr>
		</thead>
		<tbody>
			{#each snapshots as s (s.snapshot_id)}
				<tr class="border-t border-border-subtle hover:bg-fill-hover">
					<td class="py-2.5 pl-5 tabular-nums">{fullTime(s.time_ms)}</td>
					{#if showSource}<td>{s.source_name}</td>{/if}
					<td class="text-right tabular-nums">{bytes(s.size_bytes)}</td>
					<td class="pl-6 font-mono text-[13px] text-text-secondary">
						{s.short_id}
						{#if !s.present}
							<span class="{badge.base} {badge.warning} ml-2 font-sans">
								{t('backups.snap.missing')}
							</span>
						{/if}
					</td>
					<td class="pr-5 text-right">
						{#if canRestore}
							<button
								type="button"
								class="{btn.secondary} {btn.sm}"
								disabled={!s.present}
								onclick={() => onRestore(s)}
							>
								{t('backups.restore.button')}
							</button>
						{/if}
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
{/if}

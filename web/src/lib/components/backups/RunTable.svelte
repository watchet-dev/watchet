<script lang="ts">
	import type { Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { bytes, duration, fullTime, statusTone, toneText } from './format.js';
	import Dot from './Dot.svelte';
	import LoadError from './LoadError.svelte';
	import type { Paged } from './paged.svelte.js';
	import RunLogSheet from './RunLogSheet.svelte';
	import { btn } from './ui.js';

	type Props = { list: Paged<Run> };
	let { list }: Props = $props();

	let open = $state<Run | null>(null);
</script>

{#if list.error && !list.items.length}
	<div class="p-4"><LoadError error={list.error} onRetry={list.reload} /></div>
{:else if list.loading && !list.items.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('common.loading')}</p>
{:else if !list.items.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('backups.runs.empty')}</p>
{:else}
	<table class="w-full text-sm">
		<thead>
			<tr class="text-left text-[13px] text-text-tertiary">
				<th class="py-2.5 pl-5 font-normal">{t('backups.status')}</th>
				<th class="font-normal">{t('backups.runs.trigger')}</th>
				<th class="font-normal">{t('backups.runs.start')}</th>
				<th class="text-right font-normal">{t('backups.runs.duration')}</th>
				<th class="text-right font-normal">{t('backups.runs.size')}</th>
				<th class="pr-5 pl-6 font-normal">{t('backups.runs.error')}</th>
			</tr>
		</thead>
		<tbody>
			{#each list.items as r (r.id)}
				<tr class="border-t border-border-subtle hover:bg-fill-hover">
					<td class="py-2.5 pl-5">
						<span class="inline-flex items-center gap-2 {toneText[statusTone(r.status)]}">
							<Dot tone={statusTone(r.status)} />{t(`backups.run.${r.status}`)}
						</span>
					</td>
					<td class="text-text-secondary">{t(`backups.trigger.${r.trigger}`)}</td>
					<td class="tabular-nums">{fullTime(r.started_ms ?? r.created_ms)}</td>
					<td class="text-right tabular-nums">{duration(r.duration_ms)}</td>
					<td class="text-right tabular-nums">{bytes(r.dump_bytes)}</td>
					<td class="pr-5 pl-6">
						<div class="flex max-w-[420px] items-center gap-3">
							<span class="truncate text-danger" title={r.error}>{r.error}</span>
							<button
								type="button"
								class="{btn.link} ml-auto shrink-0 text-[13px]"
								onclick={() => (open = r)}
							>
								{t('backups.log.open')}
							</button>
						</div>
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
	{#if list.more}
		<div class="border-t border-border-subtle px-5 py-2.5">
			<button
				type="button"
				class="{btn.ghost} {btn.sm}"
				disabled={list.loading}
				onclick={list.loadMore}
			>
				{t('backups.show_more')}
			</button>
		</div>
	{/if}
{/if}

{#if open}<RunLogSheet run={open} onClose={() => (open = null)} />{/if}

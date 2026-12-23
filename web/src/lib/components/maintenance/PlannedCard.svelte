<script lang="ts">
	// Planned windows: schedule, next start, objects and length, with the row's actions.
	import Pencil from '@lucide/svelte/icons/pencil';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { MaintenanceWindow } from '#lib/api/types/maintenance.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime, formatStamp } from '#lib/utils/time.js';
	import { coversText, lengthText, whenText } from './format.js';

	type Props = {
		windows: MaintenanceWindow[];
		canWrite: boolean;
		onedit: (w: MaintenanceWindow) => void;
		ondelete: (w: MaintenanceWindow) => void;
	};
	let { windows, canWrite, onedit, ondelete }: Props = $props();
</script>

<Card.Root class="gap-0 pb-0">
	<Card.Header class="pb-4"><Card.Title>{t('maintenance.planned')}</Card.Title></Card.Header>
	<Table.Root class="min-w-[60rem] table-fixed border-t border-border-subtle tabular-nums">
		<Table.Header>
			<Table.Row>
				<Table.Head>{t('maintenance.col.name')}</Table.Head>
				<Table.Head class="w-56">{t('maintenance.col.when')}</Table.Head>
				<Table.Head class="w-40">{t('maintenance.col.next')}</Table.Head>
				<Table.Head class="w-24">{t('maintenance.col.length')}</Table.Head>
				<Table.Head class="w-48">{t('maintenance.col.covers')}</Table.Head>
				{#if canWrite}<Table.Head class="w-20"></Table.Head>{/if}
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each windows as w (w.id)}
				{@const covers = coversText(w.all, w.items)}
				<Table.Row>
					<Table.Cell class="truncate font-semibold" title={w.name}>{w.name}</Table.Cell>
					<Table.Cell>
						<span class="block truncate" title={whenText(w)}>{whenText(w)}</span>
						<span class="block truncate text-xs text-text-tertiary">{w.time_zone}</span>
					</Table.Cell>
					<Table.Cell title={formatStamp(w.next_start_ms)}>
						{w.next_start_ms == null ? '—' : formatDateTime(w.next_start_ms)}
					</Table.Cell>
					<Table.Cell>{lengthText(w.duration_min)}</Table.Cell>
					<Table.Cell class="truncate" title={covers}>{covers}</Table.Cell>
					{#if canWrite}
						<Table.Cell>
							<div class="flex justify-end gap-0.5">
								<Button
									variant="ghost"
									size="icon-sm"
									title={t('maintenance.edit')}
									aria-label="{t('maintenance.edit')}: {w.name}"
									onclick={() => onedit(w)}
								>
									<Pencil />
								</Button>
								<Button
									variant="ghost"
									size="icon-sm"
									title={t('maintenance.delete')}
									aria-label="{t('maintenance.delete')}: {w.name}"
									onclick={() => ondelete(w)}
								>
									<Trash2 />
								</Button>
							</div>
						</Table.Cell>
					{/if}
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</Card.Root>

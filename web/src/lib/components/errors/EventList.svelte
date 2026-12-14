<script lang="ts">
	// Every stored event of the issue (at most 50, newest first), folded under the pager: level,
	// message, release, environment, time. A click opens the event (`?event=`).
	import type { EventItem } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatStamp } from '#lib/utils/time.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { ago, levelTone } from './format.js';

	type Props = { events: EventItem[]; current: string; onpick: (id: string) => void };
	let { events, current, onpick }: Props = $props();
</script>

<details class="mt-3 border-t border-border-subtle pt-3">
	<summary class="cursor-pointer text-sm text-text-secondary hover:text-text-primary">
		{t('errors.events.toggle', { n: events.length })}
	</summary>
	<div class="mt-2 max-h-96 overflow-y-auto">
		<Table.Root class="table-fixed">
			<Table.Header>
				<Table.Row>
					<Table.Head class="w-5 pr-0">
						<span class="sr-only">{t('errors.table.level')}</span>
					</Table.Head>
					<Table.Head>{t('errors.events.message')}</Table.Head>
					<Table.Head class="w-32">{t('errors.events.release')}</Table.Head>
					<Table.Head class="w-28">{t('errors.events.env')}</Table.Head>
					<Table.Head class="w-24 text-right">{t('errors.events.time')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each events as e (e.id)}
					<Table.Row
						class="relative"
						data-state={e.id === current ? 'selected' : undefined}
						aria-current={e.id === current ? 'true' : undefined}
					>
						<Table.Cell class="pr-0">
							<span
								class="block size-2 rounded-full {tones[levelTone(e.level)].fill}"
								title={t(`errors.level.${e.level}`)}
							></span>
						</Table.Cell>
						<Table.Cell class="max-w-0">
							<!-- The message button stretches over the row (whole-row click). -->
							<button
								type="button"
								class="block w-full truncate text-left after:absolute after:inset-0"
								title={e.message || undefined}
								onclick={() => onpick(e.id)}
							>
								{e.message || t('errors.events.no_message')}
							</button>
						</Table.Cell>
						<Table.Cell class="truncate font-mono text-xs" title={e.release || undefined}>
							{e.release || '—'}
						</Table.Cell>
						<Table.Cell class="truncate font-mono text-xs" title={e.environment}>
							{e.environment || '—'}
						</Table.Cell>
						<Table.Cell class="text-right text-text-tertiary">
							<time datetime={new Date(e.ts_ms).toISOString()} title={formatStamp(e.ts_ms)}>
								{ago(e.ts_ms)}
							</time>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
</details>

<script lang="ts">
	// Reports sent by schedule: what, when next and where to, with the row's actions (S21-SCH-1).
	import Pencil from '@lucide/svelte/icons/pencil';
	import Plus from '@lucide/svelte/icons/plus';
	import Send from '@lucide/svelte/icons/send';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { ReportSchedule } from '#lib/api/types/reports.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime, formatStamp } from '#lib/utils/time.js';
	import { nameOf, type ReportOptions } from './options.svelte.js';

	type Props = {
		items: ReportSchedule[];
		options: ReportOptions;
		canWrite: boolean;
		onadd: () => void;
		onedit: (s: ReportSchedule) => void;
		onsend: (s: ReportSchedule) => void;
		ondelete: (s: ReportSchedule) => void;
	};
	let { items, options, canWrite, onadd, onedit, onsend, ondelete }: Props = $props();

	const sitesText = (s: ReportSchedule) =>
		s.scope === 'group'
			? s.group_id
				? nameOf(options.groups, s.group_id)
				: '—'
			: s.scope === 'chosen'
				? t('reports.scope.count', { n: s.site_ids?.length ?? 0 })
				: t('reports.scope.all');
	const channels = (s: ReportSchedule) =>
		s.channel_ids.map((id) => nameOf(options.channels, id)).join(', ') || '—';
</script>

{#snippet act(
	Glyph: typeof Send,
	text: string,
	s: ReportSchedule,
	run: (s: ReportSchedule) => void
)}
	<Button
		variant="ghost"
		size="icon-sm"
		title={text}
		aria-label="{text}: {s.name}"
		onclick={() => run(s)}
	>
		<Glyph />
	</Button>
{/snippet}

<Card.Root class="gap-0 pb-0">
	<Card.Header class="flex flex-row items-center justify-between gap-3 pb-4">
		<Card.Title>{t('reports.schedules')}</Card.Title>
		{#if canWrite && options.ready}
			<Button variant="outline" size="sm" onclick={onadd}>
				<Plus />{t('reports.schedule.add')}
			</Button>
		{/if}
	</Card.Header>
	{#if items.length}
		<Table.Root class="min-w-[56rem] table-fixed border-t border-border-subtle tabular-nums">
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('reports.form.name')}</Table.Head>
					<Table.Head class="w-40">{t('reports.scope')}</Table.Head>
					<Table.Head class="w-40">{t('reports.form.form')}</Table.Head>
					<Table.Head class="w-44">{t('reports.schedule.next')}</Table.Head>
					<Table.Head class="w-48">{t('reports.form.channels')}</Table.Head>
					{#if canWrite}<Table.Head class="w-28"></Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as s (s.id)}
					<Table.Row>
						<Table.Cell class="truncate font-semibold" title={s.name}>{s.name}</Table.Cell>
						<Table.Cell class="truncate" title={sitesText(s)}>{sitesText(s)}</Table.Cell>
						<Table.Cell>
							<span class="block truncate">{t(`reports.period.${s.period}`)}</span>
							<span class="block truncate text-xs text-text-tertiary">
								{t(`reports.form.${s.form}`)}
							</span>
						</Table.Cell>
						{#if s.problem}
							<Table.Cell>
								<span class="block truncate font-semibold text-danger">
									{t('reports.schedule.not_sent')}
								</span>
								<span class="block truncate text-xs text-text-tertiary">
									{t(`reports.problem.${s.problem}`)}
								</span>
							</Table.Cell>
						{:else}
							<Table.Cell title={formatStamp(s.next_ms, s.time_zone)}>
								{formatDateTime(s.next_ms)}
							</Table.Cell>
						{/if}
						<Table.Cell class="truncate" title={channels(s)}>{channels(s)}</Table.Cell>
						{#if canWrite}
							<Table.Cell>
								<div class="flex justify-end gap-0.5">
									{@render act(Send, t('reports.schedule.send'), s, onsend)}
									{@render act(Pencil, t('common.edit'), s, onedit)}
									{@render act(Trash2, t('common.delete'), s, ondelete)}
								</div>
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{:else}
		<Card.Content class="pb-5 text-sm text-text-tertiary">
			{t('reports.schedule.empty')}
		</Card.Content>
	{/if}
</Card.Root>

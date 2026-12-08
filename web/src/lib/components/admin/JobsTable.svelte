<script lang="ts">
	// Scheduled jobs of the hub (S0-OBS-3 `jobs`): schedule, state, next run, last success, failures.
	import Pager from '#lib/components/common/Pager.svelte';
	import type { JobStatus } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { formatDateTime, goTime } from '#lib/utils/time.js';

	type Props = { jobs: JobStatus[] };
	let { jobs }: Props = $props();

	const sorted = $derived([...jobs].sort((a, b) => a.Name.localeCompare(b.Name)));
	const next = (s: string) => {
		const ms = goTime(s);
		return ms ? formatDateTime(ms) : '—';
	};
</script>

<Card.Root>
	<Pager items={sorted}>
		{#snippet children(pageItems: typeof sorted)}
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head>{t('admin.sys.job')}</Table.Head>
						<Table.Head>{t('admin.sys.schedule')}</Table.Head>
						<Table.Head>{t('admin.sys.state')}</Table.Head>
						<Table.Head>{t('admin.sys.next_run')}</Table.Head>
						<Table.Head>{t('admin.sys.last_success')}</Table.Head>
						<Table.Head class="text-right">{t('admin.sys.runs')}</Table.Head>
						<Table.Head class="text-right">{t('admin.sys.failures')}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as j (j.Name)}
						{@const last = goTime(j.LastSuccess)}
						<Table.Row>
							<Table.Cell class="font-mono text-xs">{j.Name}</Table.Cell>
							<Table.Cell class="font-mono text-xs text-text-tertiary">
								{j.Schedule || '—'}
							</Table.Cell>
							<Table.Cell>
								{#if j.Running}
									<StatusBadge tone="info">{t('admin.sys.running')}</StatusBadge>
								{:else if j.LastErr}
									<StatusBadge tone="danger" title={j.LastErr}>{t('admin.sys.failed')}</StatusBadge>
								{:else}
									<StatusBadge tone="success">{t('admin.sys.ok')}</StatusBadge>
								{/if}
							</Table.Cell>
							<Table.Cell class="text-text-tertiary">{next(j.NextRun)}</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								{#if last}<TimeAgo ms={last} style="short" />{:else}—{/if}
							</Table.Cell>
							<Table.Cell class="text-right">{j.Runs}</Table.Cell>
							<Table.Cell class={['text-right', j.Failures > 0 && 'text-danger']}>
								{j.Failures}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

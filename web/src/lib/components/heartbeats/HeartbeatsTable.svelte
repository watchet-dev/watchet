<script lang="ts">
	// The heartbeats table in a card, 15 rows a page.
	import { ws } from '#lib/api/http.js';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import Pager from '#lib/components/common/Pager.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import HeartbeatRow from './HeartbeatRow.svelte';

	type Props = { slug: string; items: Heartbeat[] };
	let { slug, items }: Props = $props();
</script>

<Card.Root class="gap-0 py-0">
	<Pager {items}>
		{#snippet children(pageItems: typeof items)}
			<Table.Root class="min-w-[56rem] table-fixed">
				<Table.Header>
					<Table.Row>
						<Table.Head class="w-12">
							<span class="sr-only">{t('heartbeats.col.status')}</span>
						</Table.Head>
						<Table.Head>{t('heartbeats.col.name')}</Table.Head>
						<Table.Head class="w-56">{t('heartbeats.col.schedule')}</Table.Head>
						<Table.Head class="w-48">{t('heartbeats.col.last_ping')}</Table.Head>
						<Table.Head class="w-32 text-right">{t('heartbeats.col.due')}</Table.Head>
						<Table.Head class="w-28 text-right">{t('heartbeats.col.uptime')}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as h (h.id)}
						<HeartbeatRow heartbeat={h} href={ws(slug, `/heartbeats/${h.id}`)} />
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

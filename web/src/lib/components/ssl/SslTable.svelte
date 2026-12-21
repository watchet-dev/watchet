<script lang="ts">
	// SSL targets in a card, in the API's order (days left ascending, never checked last).
	import Pager from '#lib/components/common/Pager.svelte';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { SelectCtx } from '#lib/components/groups/selection.js';
	import SslRow from './SslRow.svelte';
	import type { SslAction } from './state.js';

	type Props = {
		slug: string;
		items: SSLTarget[];
		canWrite: boolean;
		busy: Set<string>;
		onaction: (a: SslAction, x: SSLTarget) => void;
		select?: SelectCtx;
	};
	let { slug, items, canWrite, busy, onaction, select }: Props = $props();
</script>

<Card.Root class="gap-0 py-0">
	<Pager {items}>
		{#snippet children(pageItems: typeof items)}
			<Table.Root class="{select ? 'min-w-[72.5rem]' : 'min-w-[70rem]'} table-fixed">
				<Table.Header>
					<Table.Row>
						{#if select}<Table.Head class="w-10"></Table.Head>{/if}
						<Table.Head class="w-12"><span class="sr-only">{t('ssl.col.state')}</span></Table.Head>
						<Table.Head>{t('ssl.col.host')}</Table.Head>
						<Table.Head class="w-36">{t('ssl.col.issuer')}</Table.Head>
						<Table.Head class="w-28 text-right">{t('ssl.col.valid_to')}</Table.Head>
						<Table.Head class="w-24 text-right">{t('ssl.col.days_left')}</Table.Head>
						<Table.Head class="w-28 text-center">{t('ssl.col.chain_host')}</Table.Head>
						<Table.Head class="w-36">{t('ssl.col.domain')}</Table.Head>
						<Table.Head class="w-28 text-right">{t('ssl.col.checked')}</Table.Head>
						<Table.Head class="w-36">{t('ssl.col.error')}</Table.Head>
						{#if canWrite}<Table.Head class="w-24">
								<span class="sr-only">{t('sites.col.actions')}</span>
							</Table.Head>{/if}
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each pageItems as x (x.id)}
						<SslRow
							{slug}
							{x}
							{canWrite}
							{select}
							busy={busy.has(x.id)}
							onaction={(a: SslAction) => onaction(a, x)}
						/>
					{/each}
				</Table.Body>
			</Table.Root>
		{/snippet}
	</Pager>
</Card.Root>

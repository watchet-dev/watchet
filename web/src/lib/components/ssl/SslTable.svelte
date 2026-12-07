<script lang="ts">
	// SSL targets in a card, in the API's order (days left ascending, never checked last).
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { card, th } from '#lib/components/sites/ui.js';
	import SslRow from './SslRow.svelte';
	import type { SslAction } from './state.js';

	type Props = {
		slug: string;
		items: SSLTarget[];
		canWrite: boolean;
		busy: Set<string>;
		onaction: (a: SslAction, x: SSLTarget) => void;
	};
	let { slug, items, canWrite, busy, onaction }: Props = $props();
</script>

<div class="{card} overflow-hidden">
	<table class="w-full table-fixed border-collapse">
		<thead>
			<tr>
				<th class="{th} w-12"><span class="sr-only">{t('ssl.col.state')}</span></th>
				<th class={th}>{t('ssl.col.host')}</th>
				<th class="{th} w-44">{t('ssl.col.issuer')}</th>
				<th class="{th} w-32 text-right">{t('ssl.col.valid_to')}</th>
				<th class="{th} w-28 text-right">{t('ssl.col.days_left')}</th>
				<th class="{th} w-28 text-center">{t('ssl.col.chain_host')}</th>
				<th class="{th} w-32 text-right">{t('ssl.col.checked')}</th>
				<th class="{th} w-48">{t('ssl.col.error')}</th>
				{#if canWrite}<th class="{th} w-24">
						<span class="sr-only">{t('sites.col.actions')}</span>
					</th>{/if}
			</tr>
		</thead>
		<tbody>
			{#each items as x (x.id)}
				<SslRow
					{slug}
					{x}
					{canWrite}
					busy={busy.has(x.id)}
					onaction={(a: SslAction) => onaction(a, x)}
				/>
			{/each}
		</tbody>
	</table>
</div>

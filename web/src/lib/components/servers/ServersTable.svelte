<script lang="ts">
	// The server rows of one section (or of the whole list) in a card, 15 a page. With a select
	// context each row has a checkbox over its leading column.
	import Pager from '#lib/components/common/Pager.svelte';
	import RowCheck from '#lib/components/groups/RowCheck.svelte';
	import type { SelectCtx } from '#lib/components/groups/selection.js';
	import type { LiveItem, Server, ServerAlertKind, Sparklines } from '#lib/api/types/servers.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import ServerListHead from './ServerListHead.svelte';
	import ServerRow from './ServerRow.svelte';
	import type { Effective, SparkWindow } from './metrics.js';

	type Props = {
		slug: string;
		servers: Server[];
		live: Record<string, LiveItem>;
		sparks: Sparklines | undefined;
		eff: (id: string) => Record<ServerAlertKind, Effective> | null;
		minutes: SparkWindow;
		select?: SelectCtx;
	};
	let { slug, servers, live, sparks, eff, minutes, select }: Props = $props();
</script>

<Card.Root class="gap-0 overflow-x-auto py-0">
	<ServerListHead {minutes} selecting={!!select} />
	<Pager items={servers}>
		{#snippet children(pageItems: typeof servers)}
			{#each pageItems as s (s.id)}
				<!-- As wide as a row that scrolls, so the badge and the checkbox stay on their columns. -->
				<div class="relative min-w-fit">
					<ServerRow
						server={s}
						live={live[s.id]}
						spark={sparks?.[s.id]?.cpu ?? []}
						eff={eff(s.id)}
						{slug}
						selecting={!!select}
					/>
					{#if select}
						<span class="absolute top-1/2 left-[1.125rem] -translate-y-1/2">
							<RowCheck ctx={select} id={s.id} name={s.name} />
						</span>
					{/if}
				</div>
			{/each}
		{/snippet}
	</Pager>
</Card.Root>

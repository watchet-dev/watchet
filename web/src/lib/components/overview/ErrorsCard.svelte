<script lang="ts">
	import Bug from '@lucide/svelte/icons/bug';
	import { ws } from '#lib/api/http.js';
	import type { ErrorsTile } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { formatNumber } from '#lib/utils/format.js';
	import ModuleCard from './ModuleCard.svelte';
	import { errorsState } from './summary.js';
	import TileRow from './TileRow.svelte';

	type Props = { errors: ErrorsTile; slug: string };
	let { errors: e, slug }: Props = $props();
</script>

<ModuleCard
	icon={Bug}
	title={t('nav.errors')}
	href={ws(slug, '/errors')}
	state={errorsState(e)}
	headline={e.new_24h ? tn('overview.errors.new', e.new_24h) : t('overview.errors.quiet')}
	sub={tn('overview.errors.unresolved', e.unresolved)}
>
	{#each e.top.slice(0, 5) as i (i.issue_id)}
		<TileRow tone={null} name={i.title} href={ws(slug, `/errors/issues/${i.issue_id}`)}>
			{formatNumber(i.events_24h)}
		</TileRow>
	{/each}
</ModuleCard>
